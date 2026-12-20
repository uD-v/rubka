package sys

import (
	"bufio"
	"encoding/hex"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type Listener struct {
	Addr string `json:"addr"`
	Port int    `json:"port"`
	PID  int    `json:"pid"`
	Comm string `json:"comm"`
	Unit string `json:"unit"`
}

// parseHexAddr decodes "0100007F:1F90" (little-endian per 32-bit word).
func parseHexAddr(s string) (net.IP, int) {
	ipHex, portHex, ok := strings.Cut(s, ":")
	if !ok {
		return nil, 0
	}
	port, _ := strconv.ParseUint(portHex, 16, 16)
	b, err := hex.DecodeString(ipHex)
	if err != nil {
		return nil, 0
	}
	for i := 0; i+4 <= len(b); i += 4 {
		b[i], b[i+1], b[i+2], b[i+3] = b[i+3], b[i+2], b[i+1], b[i]
	}
	return net.IP(b), int(port)
}

func listeningInodes() map[string]Listener {
	res := map[string]Listener{}
	for _, f := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		fh, err := os.Open(f)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(fh)
		sc.Scan() // header
		for sc.Scan() {
			fs := strings.Fields(sc.Text())
			if len(fs) < 10 || fs[3] != "0A" { // 0A = LISTEN
				continue
			}
			ip, port := parseHexAddr(fs[1])
			res[fs[9]] = Listener{Addr: ip.String(), Port: port}
		}
		fh.Close()
	}
	return res
}

// UnitOfPID reads the systemd unit from /proc/<pid>/cgroup.
func UnitOfPID(pid int) string {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cgroup")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		// cgroup v2: "0::/system.slice/mybot.service"; v1 has "name=systemd:" lines
		_, path, ok := strings.Cut(line, "::")
		if !ok {
			if i := strings.Index(line, ":name=systemd:"); i >= 0 {
				path = line[i+len(":name=systemd:"):]
			} else {
				continue
			}
		}
		parts := strings.Split(path, "/")
		for i := len(parts) - 1; i >= 0; i-- {
			p := parts[i]
			if strings.HasSuffix(p, ".service") || strings.HasSuffix(p, ".scope") {
				return p
			}
		}
	}
	return ""
}

// Listeners maps every listening TCP socket to its process and systemd unit.
func Listeners() []Listener {
	inodes := listeningInodes()
	if len(inodes) == 0 {
		return []Listener{}
	}
	found := map[string]bool{}
	procs, _ := filepath.Glob("/proc/[0-9]*")
	for _, p := range procs {
		pid, err := strconv.Atoi(filepath.Base(p))
		if err != nil {
			continue
		}
		fds, err := os.ReadDir(p + "/fd")
		if err != nil {
			continue
		}
		var unit, comm string
		for _, fd := range fds {
			link, err := os.Readlink(p + "/fd/" + fd.Name())
			if err != nil || !strings.HasPrefix(link, "socket:[") {
				continue
			}
			ino := link[8 : len(link)-1]
			l, ok := inodes[ino]
			if !ok || found[ino] {
				continue
			}
			if unit == "" {
				unit = UnitOfPID(pid)
				comm = strings.TrimSpace(readFile(p + "/comm"))
			}
			l.PID, l.Unit, l.Comm = pid, unit, comm
			inodes[ino] = l
			found[ino] = true
		}
	}
	// dedupe by (port, unit) — v4 and v6 sockets of the same daemon
	seen := map[string]bool{}
	out := []Listener{}
	for _, l := range inodes {
		k := strconv.Itoa(l.Port) + "|" + l.Unit + "|" + l.Addr
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	return out
}

// PortIndex returns port → listener for quick lookup (first match wins,
// preferring wildcard/loopback binds).
func PortIndex(ls []Listener) map[int]Listener {
	m := map[int]Listener{}
	for _, l := range ls {
		if _, ok := m[l.Port]; !ok || m[l.Port].Unit == "" {
			m[l.Port] = l
		}
	}
	return m
}
