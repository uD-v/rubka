package server

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/uD-v/rubka/internal/auth"
	"github.com/uD-v/rubka/internal/sys"
)

// ---- auth ----

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeErr(w, http.StatusForbidden, "cross-origin request blocked")
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Code     string `json:"code"`
		Remember bool   `json:"remember"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad request")
		return
	}
	ip := clientIP(r, s.cfg)
	ttl := time.Duration(s.cfg.SessionHours) * time.Hour
	if req.Remember {
		ttl = 30 * 24 * time.Hour
	}
	token, sess, err := s.auth.Login(strings.TrimSpace(req.Username), req.Password, req.Code, ip, r.UserAgent(), ttl)
	if err != nil {
		s.audit.log(req.Username, ip, "login", "", false, err.Error())
		code := http.StatusUnauthorized
		if errors.Is(err, auth.ErrLocked) {
			code = http.StatusTooManyRequests
		}
		// small fixed delay against brute force
		time.Sleep(400 * time.Millisecond)
		writeErr(w, code, err.Error())
		return
	}
	s.audit.log(sess.User, ip, "login", "", true, "")
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: isHTTPS(r, s.cfg), Expires: sess.Expires,
	})
	writeJSON(w, http.StatusOK, map[string]any{"user": sess.User, "expires": sess.Expires})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeErr(w, http.StatusForbidden, "cross-origin request blocked")
		return
	}
	if c, err := r.Cookie(cookieName); err == nil {
		if sess, ok := s.auth.Session(c.Value); ok {
			s.audit.log(sess.User, clientIP(r, s.cfg), "logout", "", true, "")
		}
		s.auth.Logout(c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	u, _ := s.auth.User(s.userFrom(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"user":        u.Username,
		"totp":        u.TOTPSecret != "",
		"server_name": s.cfg.ServerName,
		"domain":      s.cfg.Domain,
		"version":     s.version,
		"tmux":        sys.Has("tmux"),
		"nginx":       sys.Has("nginx"),
	})
}

// ---- overview ----

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	units, err := sys.ListUnits(false)
	if err != nil {
		units = nil
	}
	s.decorateUnits(units)
	summary := map[string]int{"custom": len(units), "running": 0, "failed": 0, "inactive": 0, "hidden": sys.CountHidden()}
	for _, u := range units {
		switch u.ActiveState {
		case "active", "reloading", "activating":
			summary["running"]++
		case "failed":
			summary["failed"]++
		default:
			summary["inactive"]++
		}
	}
	errs, _ := sys.QueryLogs(sys.LogQuery{Priority: "err", Since: "-24h", Lines: 8})
	dom := s.domains(false)
	writeJSON(w, http.StatusOK, map[string]any{
		"server_name": s.cfg.ServerName,
		"host":        sys.GetHostInfo(),
		"metrics":     s.sampler.Latest(),
		"history":     s.sampler.History(),
		"units":       units,
		"summary":     summary,
		"errors":      errs,
		"sites":       dom.Sites,
		"web_server":  dom.Server,
		"version":     s.version,
	})
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"latest": s.sampler.Latest(), "history": s.sampler.History(), "host": sys.GetHostInfo()})
}

func (s *Server) handleListeners(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, sys.Listeners())
}

// ---- services ----

func (s *Server) domains(force bool) sys.DomainsReport {
	s.domMu.Lock()
	defer s.domMu.Unlock()
	if force || time.Since(s.domAt) > 10*time.Second {
		s.domRep = sys.Domains()
		s.domAt = time.Now()
	}
	return s.domRep
}

// decorateUnits fills ports and domains from listeners + nginx.
func (s *Server) decorateUnits(units []sys.Unit) {
	dom := s.domains(false)
	byUnitPorts := map[string][]int{}
	for _, l := range dom.Listeners {
		if l.Unit != "" {
			byUnitPorts[l.Unit] = appendUniqueInt(byUnitPorts[l.Unit], l.Port)
		}
	}
	byUnitDomains := map[string][]string{}
	for _, site := range dom.Sites {
		for _, up := range site.Upstreams {
			if up.Unit != "" {
				byUnitDomains[up.Unit] = appendUniqueStr(byUnitDomains[up.Unit], site.Domain)
			}
		}
	}
	for i := range units {
		if p := byUnitPorts[units[i].Name]; p != nil {
			units[i].Ports = p
		}
		if d := byUnitDomains[units[i].Name]; d != nil {
			units[i].Domains = d
		}
	}
}

func appendUniqueInt(xs []int, v int) []int {
	for _, x := range xs {
		if x == v {
			return xs
		}
	}
	return append(xs, v)
}

func appendUniqueStr(xs []string, v string) []string {
	for _, x := range xs {
		if x == v {
			return xs
		}
	}
	return append(xs, v)
}

func (s *Server) handleServices(w http.ResponseWriter, r *http.Request) {
	all := r.URL.Query().Get("all") == "1"
	units, err := sys.ListUnits(all)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.decorateUnits(units)
	writeJSON(w, http.StatusOK, map[string]any{"units": units, "hidden": sys.CountHidden()})
}

func (s *Server) handleService(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	u, err := sys.GetUnit(name)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	us := []sys.Unit{u}
	s.decorateUnits(us)
	u = us[0]
	var route []sys.Site
	for _, site := range s.domains(false).Sites {
		for _, up := range site.Upstreams {
			if up.Unit == u.Name {
				route = append(route, site)
				break
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"unit":    u,
		"status":  sys.StatusText(name),
		"dropins": sys.DropIns(name),
		"sites":   route,
	})
}

func (s *Server) handleServiceAction(w http.ResponseWriter, r *http.Request) {
	name, action := r.PathValue("name"), r.PathValue("action")
	// never let the panel stop itself from the UI by accident
	if (action == "stop" || action == "disable") && name == "rubka.service" {
		writeErr(w, http.StatusBadRequest, "refusing to stop rubka from rubka; use the terminal")
		return
	}
	out, err := sys.UnitAction(name, action)
	s.audit.log(s.userFrom(r), clientIP(r, s.cfg), "service."+action, name, err == nil, out)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error(), "output": out})
		return
	}
	u, _ := sys.GetUnit(name)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "output": out, "unit": u})
}

func (s *Server) handleDaemonReload(w http.ResponseWriter, r *http.Request) {
	out, err := sys.DaemonReload()
	s.audit.log(s.userFrom(r), clientIP(r, s.cfg), "systemd.daemon-reload", "", err == nil, out)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---- logs ----

func logQueryFrom(r *http.Request) sys.LogQuery {
	q := r.URL.Query()
	n, _ := strconv.Atoi(q.Get("n"))
	return sys.LogQuery{Unit: q.Get("unit"), Priority: q.Get("priority"), Since: q.Get("since"), Grep: q.Get("grep"), Lines: n}
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	entries, err := sys.QueryLogs(logQueryFrom(r))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, entries)
}

// ---- files ----

func (s *Server) pathParam(w http.ResponseWriter, r *http.Request) (string, bool) {
	p, err := sys.CleanPath(r.URL.Query().Get("path"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return "", false
	}
	return p, true
}

func (s *Server) handleFileList(w http.ResponseWriter, r *http.Request) {
	p, ok := s.pathParam(w, r)
	if !ok {
		return
	}
	st, err := os.Stat(p)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	if !st.IsDir() {
		writeJSON(w, http.StatusOK, map[string]any{"path": p, "is_dir": false})
		return
	}
	ents, err := sys.ListDir(p)
	if err != nil {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": p, "is_dir": true, "entries": ents})
}

func (s *Server) handleFileRead(w http.ResponseWriter, r *http.Request) {
	p, ok := s.pathParam(w, r)
	if !ok {
		return
	}
	fc, err := sys.ReadFile(p)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, fc)
}

func (s *Server) handleFileWrite(w http.ResponseWriter, r *http.Request) {
	p, ok := s.pathParam(w, r)
	if !ok {
		return
	}
	var req struct {
		Content string    `json:"content"`
		Mtime   time.Time `json:"mtime"`
		Force   bool      `json:"force"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad request")
		return
	}
	if req.Force {
		req.Mtime = time.Time{}
	}
	res, err := sys.WriteFile(s.cfg.DataDir, p, req.Content, req.Mtime)
	s.audit.log(s.userFrom(r), clientIP(r, s.cfg), "file.write", p, err == nil, res.Backup)
	if err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, sys.ErrConflict) {
			code = http.StatusConflict
		}
		writeErr(w, code, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleFileDownload(w http.ResponseWriter, r *http.Request) {
	p, ok := s.pathParam(w, r)
	if !ok {
		return
	}
	f, err := os.Open(p)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		writeErr(w, http.StatusBadRequest, "not a file")
		return
	}
	s.audit.log(s.userFrom(r), clientIP(r, s.cfg), "file.download", p, true, "")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, filepath.Base(p)))
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, filepath.Base(p), st.ModTime(), f)
}

func (s *Server) handleFileOp(op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Path string `json:"path"`
			From string `json:"from"`
			To   string `json:"to"`
		}
		if err := readJSON(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, "bad request")
			return
		}
		var err error
		var target, detail string
		switch op {
		case "mkdir", "create", "delete":
			target, err = sys.CleanPath(req.Path)
			if err == nil {
				switch op {
				case "mkdir":
					err = sys.Mkdir(target)
				case "create":
					err = sys.CreateFile(target)
				case "delete":
					detail, err = sys.Trash(s.cfg.DataDir, target)
				}
			}
		case "rename":
			var from, to string
			from, err = sys.CleanPath(req.From)
			if err == nil {
				to, err = sys.CleanPath(req.To)
			}
			if err == nil {
				target = from + " → " + to
				err = sys.Rename(from, to)
			}
		}
		s.audit.log(s.userFrom(r), clientIP(r, s.cfg), "file."+op, target, err == nil, detail)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "trash": detail})
	}
}

// ---- domains / nginx ----

func (s *Server) handleDomains(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.domains(r.URL.Query().Get("refresh") == "1"))
}

func (s *Server) handleNginxTest(w http.ResponseWriter, r *http.Request) {
	out, ok := sys.NginxTest()
	writeJSON(w, http.StatusOK, map[string]any{"ok": ok, "output": out})
}

func (s *Server) handleNginxReload(w http.ResponseWriter, r *http.Request) {
	out, err := sys.NginxReload()
	s.audit.log(s.userFrom(r), clientIP(r, s.cfg), "nginx.reload", "", err == nil, out)
	s.domains(true)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error(), "output": out})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "output": out})
}

// ---- terminal sessions ----

func (s *Server) handleTmuxList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"tmux": sys.Has("tmux"), "sessions": listTmux(s.cfg.TerminalUser)})
}

func (s *Server) handleTmuxKill(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !sessionNameRe.MatchString(name) {
		writeErr(w, http.StatusBadRequest, "bad name")
		return
	}
	err := killTmux(s.cfg.TerminalUser, name)
	s.audit.log(s.userFrom(r), clientIP(r, s.cfg), "terminal.kill", name, err == nil, "")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	n, _ := strconv.Atoi(r.URL.Query().Get("n"))
	if n <= 0 || n > 1000 {
		n = 100
	}
	writeJSON(w, http.StatusOK, s.audit.tail(n))
}
