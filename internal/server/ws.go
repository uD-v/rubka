package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os/exec"
	"os/user"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
	"github.com/gorilla/websocket"
	"github.com/uD-v/rubka/internal/sys"
)

var sessionNameRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

func (s *Server) upgrader() websocket.Upgrader {
	return websocket.Upgrader{
		ReadBufferSize:  4096,
		WriteBufferSize: 32 * 1024,
		CheckOrigin: func(r *http.Request) bool {
			o := r.Header.Get("Origin")
			if o == "" {
				return false
			}
			u, err := url.Parse(o)
			return err == nil && strings.EqualFold(u.Host, r.Host)
		},
	}
}

type wsConn struct {
	*websocket.Conn
	mu sync.Mutex
}

func (c *wsConn) write(kind int, b []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.SetWriteDeadline(time.Now().Add(15 * time.Second))
	return c.WriteMessage(kind, b)
}

func (c *wsConn) pinger(ctx context.Context) {
	t := time.NewTicker(25 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c.mu.Lock()
			err := c.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second))
			c.mu.Unlock()
			if err != nil {
				return
			}
		}
	}
}

// ---- live logs ----

func (s *Server) handleLogStream(w http.ResponseWriter, r *http.Request) {
	q := logQueryFrom(r)
	if q.Lines == 0 {
		q.Lines = 200
	}
	up := s.upgrader()
	c, err := up.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	conn := &wsConn{Conn: c}
	defer conn.Close()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go conn.pinger(ctx)
	go func() { // detect client close
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				cancel()
				return
			}
		}
	}()
	// batch entries so the initial backlog arrives in a few frames
	var (
		bmu   sync.Mutex
		batch []sys.LogEntry
	)
	flush := func() error {
		bmu.Lock()
		if len(batch) == 0 {
			bmu.Unlock()
			return nil
		}
		b, _ := json.Marshal(batch)
		batch = batch[:0]
		bmu.Unlock()
		return conn.write(websocket.TextMessage, b)
	}
	go func() {
		t := time.NewTicker(150 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if flush() != nil {
					cancel()
					return
				}
			}
		}
	}()
	err = sys.FollowLogs(ctx, q, func(e sys.LogEntry) error {
		bmu.Lock()
		batch = append(batch, e)
		bmu.Unlock()
		return nil
	})
	_ = flush()
	if err != nil {
		msg, _ := json.Marshal(map[string]string{"error": err.Error()})
		_ = conn.write(websocket.TextMessage, msg)
	}
}

// ---- terminal ----

type termMsg struct {
	T string `json:"t"` // i = input, r = resize
	D string `json:"d"`
	C int    `json:"c"`
	R int    `json:"r"`
}

func (s *Server) shellCommand(session string) *exec.Cmd {
	inner := "exec bash -l"
	if !sys.Has("bash") {
		inner = "exec sh -l"
	}
	if sys.Has("tmux") {
		inner = "exec tmux new-session -A -s " + session + ` \; set-option -g status off \; set-option -g history-limit 20000`
	}
	tu := strings.TrimSpace(s.cfg.TerminalUser)
	var cmd *exec.Cmd
	home := "/root"
	if tu != "" && tu != "root" {
		cmd = exec.Command("runuser", "-l", tu, "-c", inner)
		if u, err := user.Lookup(tu); err == nil {
			home = u.HomeDir
		}
	} else {
		cmd = exec.Command("bash", "-lc", inner)
		if !sys.Has("bash") {
			cmd = exec.Command("sh", "-lc", inner)
		}
	}
	cmd.Dir = home
	env := []string{"TERM=xterm-256color", "COLORTERM=truecolor", "LANG=C.UTF-8", "HOME=" + home,
		"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"}
	cmd.Env = env
	return cmd
}

func (s *Server) handleTerminal(w http.ResponseWriter, r *http.Request) {
	session := r.URL.Query().Get("session")
	if session == "" {
		session = "web-1"
	}
	if !sessionNameRe.MatchString(session) {
		http.Error(w, "bad session name", http.StatusBadRequest)
		return
	}
	cols, _ := strconv.Atoi(r.URL.Query().Get("cols"))
	rows, _ := strconv.Atoi(r.URL.Query().Get("rows"))
	if cols < 10 || cols > 500 {
		cols = 120
	}
	if rows < 4 || rows > 300 {
		rows = 32
	}
	up := s.upgrader()
	c, err := up.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	conn := &wsConn{Conn: c}
	defer conn.Close()
	user := s.userFrom(r)
	s.audit.log(user, clientIP(r, s.cfg), "terminal.open", session, true, "")

	cmd := s.shellCommand(session)
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		_ = conn.write(websocket.TextMessage, []byte(`{"error":"`+jsonEscape(err.Error())+`"}`))
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer func() {
		cancel()
		_ = ptmx.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Signal(syscall.SIGHUP)
			done := make(chan struct{})
			go func() { _ = cmd.Wait(); close(done) }()
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				_ = cmd.Process.Kill()
				<-done
			}
		}
	}()
	go conn.pinger(ctx)
	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 {
				if conn.write(websocket.BinaryMessage, buf[:n]) != nil {
					cancel()
					_ = conn.Close()
					return
				}
			}
			if err != nil {
				_ = conn.write(websocket.TextMessage, []byte(`{"exit":true}`))
				cancel()
				_ = conn.Close()
				return
			}
		}
	}()
	conn.SetReadLimit(1 << 20)
	for {
		kind, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		if kind == websocket.BinaryMessage {
			if _, err := ptmx.Write(data); err != nil {
				return
			}
			continue
		}
		var m termMsg
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		switch m.T {
		case "i":
			if _, err := ptmx.Write([]byte(m.D)); err != nil {
				return
			}
		case "r":
			if m.C >= 10 && m.C <= 500 && m.R >= 4 && m.R <= 300 {
				_ = pty.Setsize(ptmx, &pty.Winsize{Cols: uint16(m.C), Rows: uint16(m.R)})
			}
		}
	}
}

type tmuxSession struct {
	Name     string `json:"name"`
	Attached int    `json:"attached"`
	Windows  int    `json:"windows"`
	Created  int64  `json:"created"`
}

func listTmux(asUser string) []tmuxSession {
	out := []tmuxSession{}
	if !sys.Has("tmux") {
		return out
	}
	args := []string{"tmux", "list-sessions", "-F", "#{session_name}\t#{session_attached}\t#{session_windows}\t#{session_created}"}
	var res string
	if asUser != "" && asUser != "root" {
		res, _ = sys.Run(5*time.Second, "runuser", append([]string{"-u", asUser, "--"}, args...)...)
	} else {
		res, _ = sys.Run(5*time.Second, args[0], args[1:]...)
	}
	for _, line := range strings.Split(strings.TrimSpace(res), "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 4 {
			continue
		}
		a, _ := strconv.Atoi(f[1])
		wn, _ := strconv.Atoi(f[2])
		cr, _ := strconv.ParseInt(f[3], 10, 64)
		out = append(out, tmuxSession{Name: f[0], Attached: a, Windows: wn, Created: cr})
	}
	return out
}

func killTmux(asUser, name string) error {
	args := []string{"tmux", "kill-session", "-t", "=" + name}
	if asUser != "" && asUser != "root" {
		_, err := sys.Run(5*time.Second, "runuser", append([]string{"-u", asUser, "--"}, args...)...)
		return err
	}
	_, err := sys.Run(5*time.Second, args[0], args[1:]...)
	return err
}

func jsonEscape(s string) string {
	b, _ := json.Marshal(s)
	return string(b[1 : len(b)-1])
}
