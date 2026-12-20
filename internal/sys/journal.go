package sys

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type LogEntry struct {
	Time     time.Time `json:"time"`
	Priority int       `json:"priority"`
	Unit     string    `json:"unit,omitempty"`
	Ident    string    `json:"ident,omitempty"`
	PID      string    `json:"pid,omitempty"`
	Message  string    `json:"message"`
	Cursor   string    `json:"cursor,omitempty"`
}

type LogQuery struct {
	Unit     string
	Priority string // 0-7 or name (err, warning, ...)
	Since    string // journalctl --since syntax, e.g. "-1h", "today"
	Grep     string
	Lines    int
}

var (
	sinceRe = regexp.MustCompile(`^(-?\d+\s?(s|sec|m|min|h|hour|hours|d|day|days|w|week)|today|yesterday|\d{4}-\d{2}-\d{2}( \d{2}:\d{2}(:\d{2})?)?)$`)
	prioRe  = regexp.MustCompile(`^([0-7]|emerg|alert|crit|err|warning|notice|info|debug)$`)
)

func (q LogQuery) args(follow bool) ([]string, error) {
	args := []string{"--no-pager", "-o", "json", "--output-fields=__REALTIME_TIMESTAMP,PRIORITY,_SYSTEMD_UNIT,SYSLOG_IDENTIFIER,_PID,MESSAGE,__CURSOR"}
	n := q.Lines
	if n <= 0 {
		n = 300
	}
	if n > 5000 {
		n = 5000
	}
	args = append(args, "-n", strconv.Itoa(n))
	if q.Unit != "" {
		if !ValidUnitName(q.Unit) {
			return nil, errors.New("invalid unit")
		}
		args = append(args, "-u", q.Unit)
	}
	if q.Priority != "" {
		if !prioRe.MatchString(q.Priority) {
			return nil, errors.New("invalid priority")
		}
		args = append(args, "-p", q.Priority)
	}
	if q.Since != "" {
		s := q.Since
		if strings.HasPrefix(s, "-") && !strings.Contains(s, " ") {
			s = strings.TrimPrefix(s, "-") + " ago"
		}
		if !sinceRe.MatchString(q.Since) {
			return nil, errors.New("invalid since")
		}
		args = append(args, "--since", s)
	}
	if q.Grep != "" {
		if len(q.Grep) > 200 {
			return nil, errors.New("pattern too long")
		}
		args = append(args, "-g", q.Grep, "--case-sensitive=false")
	}
	if follow {
		args = append(args, "-f")
	}
	return args, nil
}

func parseJournalLine(b []byte) (LogEntry, bool) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return LogEntry{}, false
	}
	str := func(k string) string {
		raw, ok := m[k]
		if !ok {
			return ""
		}
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return s
		}
		// binary fields come as arrays of bytes
		var arr []byte
		var ints []int
		if json.Unmarshal(raw, &ints) == nil {
			arr = make([]byte, len(ints))
			for i, v := range ints {
				arr[i] = byte(v)
			}
			return strings.ToValidUTF8(string(arr), "�")
		}
		return ""
	}
	e := LogEntry{Message: stripANSI(str("MESSAGE")), Unit: str("_SYSTEMD_UNIT"), Ident: str("SYSLOG_IDENTIFIER"), PID: str("_PID"), Cursor: str("__CURSOR")}
	if us, err := strconv.ParseInt(str("__REALTIME_TIMESTAMP"), 10, 64); err == nil {
		e.Time = time.UnixMicro(us)
	}
	e.Priority = 6
	if p, err := strconv.Atoi(str("PRIORITY")); err == nil {
		e.Priority = p
	}
	return e, true
}

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

func stripANSI(s string) string { return ansiRe.ReplaceAllString(s, "") }

// QueryLogs returns the last N matching journal entries.
func QueryLogs(q LogQuery) ([]LogEntry, error) {
	args, err := q.args(false)
	if err != nil {
		return nil, err
	}
	out, err := Run(30*time.Second, "journalctl", args...)
	if err != nil && out == "" {
		// journalctl -g exits 1 when nothing matches
		if strings.Contains(err.Error(), "exit status 1") && q.Grep != "" {
			return []LogEntry{}, nil
		}
		return nil, err
	}
	entries := []LogEntry{}
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 1024*1024), 4*1024*1024)
	for sc.Scan() {
		if e, ok := parseJournalLine(sc.Bytes()); ok {
			entries = append(entries, e)
		}
	}
	return entries, nil
}

// FollowLogs streams entries until ctx is cancelled.
func FollowLogs(ctx context.Context, q LogQuery, fn func(LogEntry) error) error {
	if q.Lines <= 0 {
		q.Lines = 200
	}
	args, err := q.args(true)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "journalctl", args...)
	cmd.Env = append(cmd.Environ(), "LANG=C.UTF-8", "SYSTEMD_COLORS=0")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	r := bufio.NewReaderSize(stdout, 64*1024)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			if e, ok := parseJournalLine(line); ok {
				if err := fn(e); err != nil {
					return err
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) || ctx.Err() != nil {
				return nil
			}
			return err
		}
	}
}
