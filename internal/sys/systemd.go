package sys

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Unit struct {
	Name          string    `json:"name"`
	Description   string    `json:"description"`
	LoadState     string    `json:"load_state"`
	ActiveState   string    `json:"active_state"`
	SubState      string    `json:"sub_state"`
	Result        string    `json:"result"`
	UnitFileState string    `json:"unit_file_state"`
	FragmentPath  string    `json:"fragment_path"`
	MainPID       int       `json:"main_pid"`
	MemoryBytes   uint64    `json:"memory_bytes"`
	CPUNanos      uint64    `json:"cpu_nanos"`
	ActiveSince   time.Time `json:"active_since,omitempty"`
	ExecStart     string    `json:"exec_start,omitempty"`
	WorkingDir    string    `json:"working_dir,omitempty"`
	User          string    `json:"user,omitempty"`
	NextRun       time.Time `json:"next_run,omitempty"`
	Custom        bool      `json:"custom"`
	// Filled by the server from the port map.
	Ports   []int    `json:"ports"`
	Domains []string `json:"domains"`
}

var unitNameRe = regexp.MustCompile(`^[A-Za-z0-9@._:\-\\]+\.(service|timer|socket|path|target|mount)$`)

func ValidUnitName(n string) bool { return unitNameRe.MatchString(n) && len(n) < 256 }

const customDir = "/etc/systemd/system"

// customUnitNames lists units the admin created: regular files (not symlinks)
// directly in /etc/systemd/system. Templates (foo@.service) are skipped.
func customUnitNames() []string {
	ents, err := os.ReadDir(customDir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		n := e.Name()
		if !(strings.HasSuffix(n, ".service") || strings.HasSuffix(n, ".timer")) || strings.Contains(n, "@.") {
			continue
		}
		if e.Type()&os.ModeSymlink != 0 || !e.Type().IsRegular() {
			continue
		}
		out = append(out, n)
	}
	return out
}

func allUnitNames() ([]string, error) {
	out, err := Run(15*time.Second, "systemctl", "list-units", "--all", "--type=service,timer", "--no-legend", "--no-pager", "--plain")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var names []string
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		n := strings.TrimLeft(f[0], "●* ")
		if ValidUnitName(n) && !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	for _, n := range customUnitNames() {
		if !seen[n] {
			names = append(names, n)
		}
	}
	return names, nil
}

var showProps = []string{"Id", "Description", "LoadState", "ActiveState", "SubState", "Result", "UnitFileState",
	"FragmentPath", "MainPID", "MemoryCurrent", "CPUUsageNSec", "ActiveEnterTimestamp", "ExecStart",
	"WorkingDirectory", "User", "NextElapseUSecRealtime"}

func parseShowBlocks(out string) []map[string]string {
	var res []map[string]string
	cur := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == "" {
			if len(cur) > 0 {
				res = append(res, cur)
				cur = map[string]string{}
			}
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if ok {
			cur[k] = v
		}
	}
	if len(cur) > 0 {
		res = append(res, cur)
	}
	return res
}

func parseSystemdTime(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" || s == "n/a" {
		return time.Time{}
	}
	// --timestamp=unix gives "@1734725441"
	if strings.HasPrefix(s, "@") {
		if v, err := strconv.ParseInt(s[1:], 10, 64); err == nil && v > 0 {
			return time.Unix(v, 0)
		}
		return time.Time{}
	}
	// Older systemd: "Wed 2026-12-17 22:10:41 EET" in the host's local zone.
	const layout = "Mon 2006-01-02 15:04:05"
	if len(s) >= len(layout) {
		if t, err := time.ParseInLocation(layout, s[:len(layout)], time.Local); err == nil {
			return t
		}
	}
	return time.Time{}
}

var execPathRe = regexp.MustCompile(`argv\[\]=([^;]*);`)

func unitFromProps(p map[string]string) Unit {
	u := Unit{
		Name:          p["Id"],
		Description:   p["Description"],
		LoadState:     p["LoadState"],
		ActiveState:   p["ActiveState"],
		SubState:      p["SubState"],
		Result:        p["Result"],
		UnitFileState: p["UnitFileState"],
		FragmentPath:  p["FragmentPath"],
		WorkingDir:    p["WorkingDirectory"],
		User:          p["User"],
		Ports:         []int{},
		Domains:       []string{},
	}
	u.MainPID, _ = strconv.Atoi(p["MainPID"])
	if v, err := strconv.ParseUint(p["MemoryCurrent"], 10, 64); err == nil && v < 1<<60 {
		u.MemoryBytes = v
	}
	if v, err := strconv.ParseUint(p["CPUUsageNSec"], 10, 64); err == nil && v < 1<<62 {
		u.CPUNanos = v
	}
	if u.ActiveState == "active" || u.ActiveState == "reloading" {
		u.ActiveSince = parseSystemdTime(p["ActiveEnterTimestamp"])
	}
	if m := execPathRe.FindStringSubmatch(p["ExecStart"]); m != nil {
		u.ExecStart = strings.TrimSpace(m[1])
	}
	u.NextRun = parseSystemdTime(p["NextElapseUSecRealtime"])
	u.Custom = isCustom(u.FragmentPath)
	return u
}

func isCustom(fragment string) bool {
	if fragment == "" || filepath.Dir(fragment) != customDir {
		return false
	}
	fi, err := os.Lstat(fragment)
	return err == nil && fi.Mode().IsRegular()
}

func showUnits(names []string) ([]Unit, error) {
	if len(names) == 0 {
		return []Unit{}, nil
	}
	var units []Unit
	for i := 0; i < len(names); i += 100 {
		j := min(i+100, len(names))
		args := append([]string{"show", "--no-pager", "--timestamp=unix", "-p", strings.Join(showProps, ",")}, names[i:j]...)
		out, err := Run(20*time.Second, "systemctl", args...)
		if err != nil && out == "" {
			// systemd < 248 has no --timestamp
			out, err = Run(20*time.Second, "systemctl", append([]string{"show", "--no-pager", "-p", strings.Join(showProps, ",")}, names[i:j]...)...)
			if err != nil && out == "" {
				return nil, err
			}
		}
		for _, b := range parseShowBlocks(out) {
			if b["Id"] == "" {
				continue
			}
			units = append(units, unitFromProps(b))
		}
	}
	return units, nil
}

// ListUnits returns custom units, or every loaded service/timer when all=true.
func ListUnits(all bool) ([]Unit, error) {
	var names []string
	if all {
		var err error
		if names, err = allUnitNames(); err != nil {
			return nil, err
		}
	} else {
		names = customUnitNames()
	}
	units, err := showUnits(names)
	if err != nil {
		return nil, err
	}
	sort.Slice(units, func(i, j int) bool {
		ri, rj := rank(units[i]), rank(units[j])
		if ri != rj {
			return ri < rj
		}
		return units[i].Name < units[j].Name
	})
	return units, nil
}

func rank(u Unit) int {
	switch {
	case u.ActiveState == "failed":
		return 0
	case u.Custom:
		return 1
	default:
		return 2
	}
}

// CountHidden returns how many service/timer units exist that are not custom.
func CountHidden() int {
	names, err := allUnitNames()
	if err != nil {
		return 0
	}
	custom := map[string]bool{}
	for _, n := range customUnitNames() {
		custom[n] = true
	}
	c := 0
	for _, n := range names {
		if !custom[n] {
			c++
		}
	}
	return c
}

func GetUnit(name string) (Unit, error) {
	if !ValidUnitName(name) {
		return Unit{}, errors.New("invalid unit name")
	}
	us, err := showUnits([]string{name})
	if err != nil {
		return Unit{}, err
	}
	if len(us) == 0 || us[0].LoadState == "not-found" {
		return Unit{}, errors.New("unit not found")
	}
	return us[0], nil
}

var allowedActions = map[string]bool{"start": true, "stop": true, "restart": true, "reload": true,
	"enable": true, "disable": true, "reset-failed": true}

func UnitAction(name, action string) (string, error) {
	if !ValidUnitName(name) {
		return "", errors.New("invalid unit name")
	}
	if !allowedActions[action] {
		return "", errors.New("unknown action")
	}
	args := []string{action, "--no-pager"}
	if action == "enable" || action == "disable" {
		args = append(args, "--now")
	}
	args = append(args, name)
	out, ok := Combined(60*time.Second, "systemctl", args...)
	if !ok {
		return out, errors.New(firstLine(out))
	}
	return out, nil
}

func DaemonReload() (string, error) {
	out, ok := Combined(60*time.Second, "systemctl", "daemon-reload")
	if !ok {
		return out, errors.New(firstLine(out))
	}
	return out, nil
}

func StatusText(name string) string {
	if !ValidUnitName(name) {
		return ""
	}
	out, _ := Combined(10*time.Second, "systemctl", "status", "--no-pager", "--lines=0", "--full", name)
	return out
}

// DropIns lists override files for a unit.
func DropIns(name string) []string {
	var res []string
	for _, base := range []string{"/etc/systemd/system", "/run/systemd/system"} {
		m, _ := filepath.Glob(filepath.Join(base, name+".d", "*.conf"))
		res = append(res, m...)
	}
	return res
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i > 0 {
		return s[:i]
	}
	if s == "" {
		return "command failed"
	}
	return s
}
