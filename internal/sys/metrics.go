package sys

import (
	"bufio"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type HostInfo struct {
	Hostname string  `json:"hostname"`
	OS       string  `json:"os"`
	Kernel   string  `json:"kernel"`
	Arch     string  `json:"arch"`
	CPUs     int     `json:"cpus"`
	UptimeS  float64 `json:"uptime_s"`
	BootTime int64   `json:"boot_time"`
}

type Metrics struct {
	Time      int64      `json:"time"`
	CPUPct    float64    `json:"cpu_pct"`
	Load      [3]float64 `json:"load"`
	MemTotal  uint64     `json:"mem_total"`
	MemUsed   uint64     `json:"mem_used"`
	SwapTotal uint64     `json:"swap_total"`
	SwapUsed  uint64     `json:"swap_used"`
	DiskTotal uint64     `json:"disk_total"`
	DiskUsed  uint64     `json:"disk_used"`
	NetRxBps  float64    `json:"net_rx_bps"`
	NetTxBps  float64    `json:"net_tx_bps"`
}

func readFile(p string) string {
	b, _ := os.ReadFile(p)
	return string(b)
}

func GetHostInfo() HostInfo {
	h := HostInfo{Arch: runtime.GOARCH, CPUs: runtime.NumCPU()}
	h.Hostname, _ = os.Hostname()
	for _, line := range strings.Split(readFile("/etc/os-release"), "\n") {
		if v, ok := strings.CutPrefix(line, "PRETTY_NAME="); ok {
			h.OS = strings.Trim(v, `"`)
		}
	}
	h.Kernel = strings.TrimSpace(readFile("/proc/sys/kernel/osrelease"))
	if f := strings.Fields(readFile("/proc/uptime")); len(f) > 0 {
		h.UptimeS, _ = strconv.ParseFloat(f[0], 64)
		h.BootTime = time.Now().Unix() - int64(h.UptimeS)
	}
	return h
}

type cpuSample struct{ idle, total uint64 }

func readCPU() cpuSample {
	line, _, _ := strings.Cut(readFile("/proc/stat"), "\n")
	f := strings.Fields(line)
	var s cpuSample
	for i := 1; i < len(f); i++ {
		v, _ := strconv.ParseUint(f[i], 10, 64)
		if i == 9 || i == 10 { // guest, guest_nice are included in user/nice
			continue
		}
		s.total += v
		if i == 4 || i == 5 { // idle + iowait
			s.idle += v
		}
	}
	return s
}

func readNet() (rx, tx uint64) {
	sc := bufio.NewScanner(strings.NewReader(readFile("/proc/net/dev")))
	for sc.Scan() {
		name, rest, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		if name == "lo" || strings.HasPrefix(name, "veth") || strings.HasPrefix(name, "docker") || strings.HasPrefix(name, "br-") {
			continue
		}
		f := strings.Fields(rest)
		if len(f) < 9 {
			continue
		}
		r, _ := strconv.ParseUint(f[0], 10, 64)
		t, _ := strconv.ParseUint(f[8], 10, 64)
		rx += r
		tx += t
	}
	return
}

func readMem() (total, avail, swapT, swapF uint64) {
	sc := bufio.NewScanner(strings.NewReader(readFile("/proc/meminfo")))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 2 {
			continue
		}
		v, _ := strconv.ParseUint(f[1], 10, 64)
		v *= 1024
		switch f[0] {
		case "MemTotal:":
			total = v
		case "MemAvailable:":
			avail = v
		case "SwapTotal:":
			swapT = v
		case "SwapFree:":
			swapF = v
		}
	}
	return
}

// Sampler keeps a rolling history of host metrics.
type Sampler struct {
	mu      sync.RWMutex
	hist    []Metrics
	lastCPU cpuSample
	lastRx  uint64
	lastTx  uint64
	lastT   time.Time
}

const historyLen = 150 // 5 minutes at 2s

func NewSampler() *Sampler {
	s := &Sampler{lastCPU: readCPU(), lastT: time.Now()}
	s.lastRx, s.lastTx = readNet()
	return s
}

func (s *Sampler) Run(stop <-chan struct{}) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			s.sample()
		}
	}
}

func (s *Sampler) sample() {
	now := time.Now()
	m := Metrics{Time: now.Unix()}
	c := readCPU()
	dt := float64(c.total - s.lastCPU.total)
	if dt > 0 {
		m.CPUPct = 100 * (1 - float64(c.idle-s.lastCPU.idle)/dt)
	}
	s.lastCPU = c
	if f := strings.Fields(readFile("/proc/loadavg")); len(f) >= 3 {
		for i := 0; i < 3; i++ {
			m.Load[i], _ = strconv.ParseFloat(f[i], 64)
		}
	}
	total, avail, st, sf := readMem()
	m.MemTotal, m.MemUsed, m.SwapTotal, m.SwapUsed = total, total-avail, st, st-sf
	var fs syscall.Statfs_t
	if syscall.Statfs("/", &fs) == nil {
		m.DiskTotal = fs.Blocks * uint64(fs.Bsize)
		m.DiskUsed = (fs.Blocks - fs.Bfree) * uint64(fs.Bsize)
	}
	rx, tx := readNet()
	if secs := now.Sub(s.lastT).Seconds(); secs > 0 && rx >= s.lastRx && tx >= s.lastTx {
		m.NetRxBps = float64(rx-s.lastRx) / secs
		m.NetTxBps = float64(tx-s.lastTx) / secs
	}
	s.lastRx, s.lastTx, s.lastT = rx, tx, now
	s.mu.Lock()
	s.hist = append(s.hist, m)
	if len(s.hist) > historyLen {
		s.hist = s.hist[len(s.hist)-historyLen:]
	}
	s.mu.Unlock()
}

func (s *Sampler) Latest() Metrics {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.hist) == 0 {
		return Metrics{}
	}
	return s.hist[len(s.hist)-1]
}

func (s *Sampler) History() []Metrics {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]Metrics(nil), s.hist...)
}
