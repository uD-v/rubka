// Package server exposes rubka's HTTP API, WebSockets and the embedded UI.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/uD-v/rubka/internal/auth"
	"github.com/uD-v/rubka/internal/config"
	"github.com/uD-v/rubka/internal/sys"
	"github.com/uD-v/rubka/web"
)

const cookieName = "rubka_session"

type Server struct {
	cfg     *config.Config
	auth    *auth.Store
	sampler *sys.Sampler
	audit   *auditLog
	version string

	domMu  sync.Mutex
	domAt  time.Time
	domRep sys.DomainsReport
}

func New(cfg *config.Config, version string) (*Server, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, err
	}
	st, err := auth.Open(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	if !st.HasUsers() {
		return nil, errors.New("no users configured: run `rubka init` first")
	}
	return &Server{
		cfg:     cfg,
		auth:    st,
		sampler: sys.NewSampler(),
		audit:   &auditLog{path: cfg.Path("audit.log")},
		version: version,
	}, nil
}

type ctxKey struct{}

func (s *Server) userFrom(r *http.Request) string {
	if v, ok := r.Context().Value(ctxKey{}).(*auth.Session); ok {
		return v.User
	}
	return ""
}

// clientIP returns the real client address, honouring nginx headers only
// when the direct peer is loopback.
func clientIP(r *http.Request, cfg *config.Config) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if cfg.TrustProxyHeaders && ip != nil && ip.IsLoopback() {
		if x := strings.TrimSpace(r.Header.Get("X-Real-IP")); x != "" && net.ParseIP(x) != nil {
			return x
		}
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			first := strings.TrimSpace(strings.Split(xff, ",")[0])
			if net.ParseIP(first) != nil {
				return first
			}
		}
	}
	return host
}

func isHTTPS(r *http.Request, cfg *config.Config) bool {
	if r.TLS != nil {
		return true
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	return cfg.TrustProxyHeaders && ip != nil && ip.IsLoopback() && r.Header.Get("X-Forwarded-Proto") == "https"
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

// ---- middleware ----

func (s *Server) secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self' ws: wss:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if isHTTPS(r, s.cfg) {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		ip := net.ParseIP(clientIP(r, s.cfg))
		if !s.cfg.IPAllowed(ip) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
		next.ServeHTTP(w, r)
	})
}

// requireAuth checks the session cookie and, for state-changing requests,
// a custom header plus same-origin to block CSRF.
func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(cookieName)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "not signed in")
			return
		}
		sess, ok := s.auth.Session(c.Value)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "session expired")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if !sameOrigin(r) {
				writeErr(w, http.StatusForbidden, "cross-origin request blocked")
				return
			}
		}
		next(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, sess)))
	}
}

func sameOrigin(r *http.Request) bool {
	if r.Header.Get("X-Rubka") != "1" {
		return false
	}
	o := r.Header.Get("Origin")
	if o == "" {
		return true // header requirement already rules out simple cross-site forms
	}
	u, err := url.Parse(o)
	return err == nil && strings.EqualFold(u.Host, r.Host)
}

// ---- routes ----

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	a := s.requireAuth

	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/logout", s.handleLogout)
	mux.HandleFunc("GET /api/me", a(s.handleMe))

	mux.HandleFunc("GET /api/overview", a(s.handleOverview))
	mux.HandleFunc("GET /api/metrics", a(s.handleMetrics))
	mux.HandleFunc("GET /api/listeners", a(s.handleListeners))

	mux.HandleFunc("GET /api/services", a(s.handleServices))
	mux.HandleFunc("GET /api/services/{name}", a(s.handleService))
	mux.HandleFunc("POST /api/services/{name}/{action}", a(s.handleServiceAction))
	mux.HandleFunc("POST /api/daemon-reload", a(s.handleDaemonReload))

	mux.HandleFunc("GET /api/logs", a(s.handleLogs))
	mux.HandleFunc("GET /api/logs/stream", a(s.handleLogStream))

	mux.HandleFunc("GET /api/files", a(s.handleFileList))
	mux.HandleFunc("GET /api/files/content", a(s.handleFileRead))
	mux.HandleFunc("PUT /api/files/content", a(s.handleFileWrite))
	mux.HandleFunc("GET /api/files/download", a(s.handleFileDownload))
	mux.HandleFunc("POST /api/files/mkdir", a(s.handleFileOp("mkdir")))
	mux.HandleFunc("POST /api/files/create", a(s.handleFileOp("create")))
	mux.HandleFunc("POST /api/files/rename", a(s.handleFileOp("rename")))
	mux.HandleFunc("POST /api/files/delete", a(s.handleFileOp("delete")))

	mux.HandleFunc("GET /api/domains", a(s.handleDomains))
	mux.HandleFunc("POST /api/nginx/test", a(s.handleNginxTest))
	mux.HandleFunc("POST /api/nginx/reload", a(s.handleNginxReload))

	mux.HandleFunc("GET /api/terminal", a(s.handleTerminal))
	mux.HandleFunc("GET /api/terminal/sessions", a(s.handleTmuxList))
	mux.HandleFunc("POST /api/terminal/sessions/{name}/kill", a(s.handleTmuxKill))

	mux.HandleFunc("GET /api/audit", a(s.handleAudit))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { writeErr(w, http.StatusNotFound, "not found") })

	mux.Handle("/", s.staticHandler())
	return s.secure(mux)
}

func (s *Server) staticHandler() http.Handler {
	sub, err := fs.Sub(web.Static, "static")
	if err != nil {
		panic(err)
	}
	files := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		if _, err := fs.Stat(sub, p); err != nil {
			// SPA fallback
			r2 := *r
			u := *r.URL
			u.Path = "/"
			r2.URL = &u
			w.Header().Set("Cache-Control", "no-cache")
			files.ServeHTTP(w, &r2)
			return
		}
		if strings.HasPrefix(p, "vendor/") {
			w.Header().Set("Cache-Control", "public, max-age=604800")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
}

// Run starts the sampler and HTTP server until ctx is done.
func (s *Server) Run(ctx context.Context) error {
	stop := make(chan struct{})
	go s.sampler.Run(stop)
	defer close(stop)
	srv := &http.Server{
		Addr:              s.cfg.Listen,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Printf("rubka %s listening on %s", s.version, s.cfg.Listen)
	select {
	case <-ctx.Done():
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(sctx)
	case err := <-errc:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
