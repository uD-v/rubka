package server

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"sync"
	"time"
)

type auditEntry struct {
	Time   time.Time `json:"time"`
	User   string    `json:"user"`
	IP     string    `json:"ip"`
	Action string    `json:"action"`
	Target string    `json:"target"`
	OK     bool      `json:"ok"`
	Detail string    `json:"detail,omitempty"`
}

type auditLog struct {
	path string
	mu   sync.Mutex
}

func (a *auditLog) log(user, ip, action, target string, ok bool, detail string) {
	if len(detail) > 500 {
		detail = detail[:500] + "…"
	}
	b, _ := json.Marshal(auditEntry{Time: time.Now().UTC(), User: user, IP: ip, Action: action, Target: target, OK: ok, Detail: detail})
	a.mu.Lock()
	defer a.mu.Unlock()
	f, err := os.OpenFile(a.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

// tail returns the last n entries, newest first.
func (a *auditLog) tail(n int) []auditEntry {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []auditEntry{}
	f, err := os.Open(a.path)
	if err != nil {
		return out
	}
	defer f.Close()
	const window = 512 * 1024
	if st, err := f.Stat(); err == nil && st.Size() > window {
		_, _ = f.Seek(st.Size()-window, io.SeekStart)
	}
	var all []auditEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		var e auditEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			all = append(all, e)
		}
	}
	for i := len(all) - 1; i >= 0 && len(out) < n; i-- {
		out = append(out, all[i])
	}
	return out
}
