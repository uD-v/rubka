package sys

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

type directive struct {
	name     string
	args     []string
	children []*directive
	file     string
	line     int
}

// parseNginx parses `nginx -T` output into a directive tree.
func parseNginx(src string) []*directive {
	type tok struct {
		s    string
		kind byte // 'w' word, '{', '}', ';'
		file string
		line int
	}
	var toks []tok
	file, line := "", 1
	i := 0
	for i < len(src) {
		c := src[i]
		switch {
		case c == '\n':
			line++
			i++
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case c == '#':
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				j = len(src) - i
			}
			cm := src[i : i+j]
			if f, ok := strings.CutPrefix(cm, "# configuration file "); ok {
				file = strings.TrimSuffix(strings.TrimSpace(f), ":")
				line = 0
			}
			i += j
		case c == '{' || c == '}' || c == ';':
			toks = append(toks, tok{s: string(c), kind: c, file: file, line: line})
			i++
		case c == '"' || c == '\'':
			q := c
			j := i + 1
			var b strings.Builder
			for j < len(src) && src[j] != q {
				if src[j] == '\\' && j+1 < len(src) {
					j++
				}
				if src[j] == '\n' {
					line++
				}
				b.WriteByte(src[j])
				j++
			}
			toks = append(toks, tok{s: b.String(), kind: 'w', file: file, line: line})
			i = j + 1
		default:
			j := i
			for j < len(src) && !strings.ContainsRune(" \t\r\n{};", rune(src[j])) {
				if src[j] == '#' && j > i {
					break
				}
				j++
			}
			toks = append(toks, tok{s: src[i:j], kind: 'w', file: file, line: line})
			i = j
		}
	}
	pos := 0
	var parseBlock func() []*directive
	parseBlock = func() []*directive {
		var out []*directive
		var cur *directive
		for pos < len(toks) {
			t := toks[pos]
			pos++
			switch t.kind {
			case 'w':
				if cur == nil {
					cur = &directive{name: t.s, file: t.file, line: t.line}
				} else {
					cur.args = append(cur.args, t.s)
				}
			case ';':
				if cur != nil {
					out = append(out, cur)
					cur = nil
				}
			case '{':
				if cur == nil {
					cur = &directive{}
				}
				cur.children = parseBlock()
				out = append(out, cur)
				cur = nil
			case '}':
				return out
			}
		}
		return out
	}
	return parseBlock()
}

type Location struct {
	Path      string `json:"path"`
	ProxyPass string `json:"proxy_pass,omitempty"`
	Return    string `json:"return,omitempty"`
	Root      string `json:"root,omitempty"`
}

type Upstream struct {
	Target    string `json:"target"`           // as written, e.g. http://127.0.0.1:8080/webhook
	Host      string `json:"host"`             // 127.0.0.1
	Port      int    `json:"port"`             // 8080
	Socket    string `json:"socket,omitempty"` // unix socket path
	Local     bool   `json:"local"`
	Listening bool   `json:"listening"`
	Unit      string `json:"unit,omitempty"`
	PID       int    `json:"pid,omitempty"`
}

type Site struct {
	Domain     string     `json:"domain"`
	Aliases    []string   `json:"aliases"`
	Listen     []string   `json:"listen"`
	SSL        bool       `json:"ssl"`
	CertPath   string     `json:"cert_path,omitempty"`
	CertUntil  time.Time  `json:"cert_until,omitempty"`
	CertIssuer string     `json:"cert_issuer,omitempty"`
	File       string     `json:"file"`
	Line       int        `json:"line"`
	Locations  []Location `json:"locations"`
	Redirect   string     `json:"redirect,omitempty"`
	Root       string     `json:"root,omitempty"`
	Upstreams  []Upstream `json:"upstreams"`
	Status     string     `json:"status"` // ok | redirect | static | broken
}

type DomainsReport struct {
	Server    string     `json:"server"` // nginx | none
	Error     string     `json:"error,omitempty"`
	Sites     []Site     `json:"sites"`
	Listeners []Listener `json:"listeners"`
}

func firstArg(d *directive) string {
	if len(d.args) > 0 {
		return d.args[0]
	}
	return ""
}

func certInfo(path string) (time.Time, string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return time.Time{}, ""
	}
	blk, _ := pem.Decode(b)
	if blk == nil {
		return time.Time{}, ""
	}
	c, err := x509.ParseCertificate(blk.Bytes)
	if err != nil {
		return time.Time{}, ""
	}
	iss := c.Issuer.Organization
	name := c.Issuer.CommonName
	if len(iss) > 0 {
		name = iss[0]
	}
	return c.NotAfter, name
}

func resolveUpstream(target string, upstreams map[string][]string, ports map[int]Listener) []Upstream {
	t := target
	if strings.Contains(t, "$") {
		return []Upstream{{Target: target}}
	}
	if !strings.Contains(t, "://") {
		t = "http://" + t
	}
	// unix sockets: http://unix:/run/app.sock:/path
	if strings.Contains(t, "://unix:") {
		sock := strings.SplitN(strings.SplitN(t, "://unix:", 2)[1], ":", 2)[0]
		_, err := os.Stat(sock)
		return []Upstream{{Target: target, Socket: sock, Local: true, Listening: err == nil}}
	}
	u, err := url.Parse(t)
	if err != nil {
		return []Upstream{{Target: target}}
	}
	if servers, ok := upstreams[u.Hostname()]; ok {
		var out []Upstream
		for _, s := range servers {
			out = append(out, resolveUpstream(strings.Replace(t, u.Host, s, 1), nil, ports)...)
		}
		for i := range out {
			out[i].Target = target + " → " + out[i].Host + ":" + strconv.Itoa(out[i].Port)
		}
		return out
	}
	host := u.Hostname()
	port, _ := strconv.Atoi(u.Port())
	if port == 0 {
		port = 80
		if u.Scheme == "https" {
			port = 443
		}
	}
	up := Upstream{Target: target, Host: host, Port: port}
	switch host {
	case "127.0.0.1", "localhost", "0.0.0.0", "::1", "[::1]", "::":
		up.Local = true
	}
	if up.Local {
		if l, ok := ports[port]; ok {
			up.Listening, up.Unit, up.PID = true, l.Unit, l.PID
		}
	}
	return []Upstream{up}
}

// Domains parses `nginx -T` and links proxy targets to listening units.
func Domains() DomainsReport {
	ls := Listeners()
	rep := DomainsReport{Server: "none", Sites: []Site{}, Listeners: ls}
	if !Has("nginx") {
		return rep
	}
	rep.Server = "nginx"
	out, ok := Combined(20*time.Second, "nginx", "-T")
	if !ok && !strings.Contains(out, "# configuration file") {
		rep.Error = firstLine(out)
		return rep
	}
	if !ok {
		rep.Error = "nginx -T reported errors: " + firstLine(out)
	}
	tree := parseNginx(out)
	ports := PortIndex(ls)
	upstreams := map[string][]string{}
	var servers []*directive
	var walk func([]*directive)
	walk = func(ds []*directive) {
		for _, d := range ds {
			switch d.name {
			case "upstream":
				for _, c := range d.children {
					if c.name == "server" && len(c.args) > 0 {
						upstreams[firstArg(d)] = append(upstreams[firstArg(d)], c.args[0])
					}
				}
			case "server":
				if d.children != nil {
					servers = append(servers, d)
					continue
				}
			}
			if d.children != nil {
				walk(d.children)
			}
		}
	}
	walk(tree)
	for _, srv := range servers {
		s := Site{File: srv.file, Line: srv.line, Locations: []Location{}, Upstreams: []Upstream{}, Aliases: []string{}, Listen: []string{}}
		var names []string
		var collectLoc func(prefix string, ds []*directive)
		collectLoc = func(prefix string, ds []*directive) {
			for _, c := range ds {
				if c.name != "location" {
					continue
				}
				loc := Location{Path: strings.Join(c.args, " ")}
				for _, cc := range c.children {
					switch cc.name {
					case "proxy_pass", "grpc_pass", "uwsgi_pass", "fastcgi_pass":
						loc.ProxyPass = firstArg(cc)
					case "return":
						loc.Return = strings.Join(cc.args, " ")
					case "root", "alias":
						loc.Root = firstArg(cc)
					}
				}
				s.Locations = append(s.Locations, loc)
				collectLoc(loc.Path, c.children)
			}
		}
		for _, c := range srv.children {
			switch c.name {
			case "server_name":
				for _, n := range c.args {
					if n != "_" && n != "" && n != `""` {
						names = append(names, n)
					}
				}
			case "listen":
				s.Listen = append(s.Listen, strings.Join(c.args, " "))
				for _, a := range c.args {
					if a == "ssl" || strings.HasSuffix(firstArg(c), "443") {
						s.SSL = true
					}
				}
			case "ssl_certificate":
				s.CertPath = firstArg(c)
			case "return":
				s.Redirect = strings.Join(c.args, " ")
			case "root":
				s.Root = firstArg(c)
			case "proxy_pass":
				s.Locations = append(s.Locations, Location{Path: "(server)", ProxyPass: firstArg(c)})
			}
		}
		collectLoc("", srv.children)
		if len(names) == 0 {
			continue
		}
		if s.CertPath != "" {
			s.SSL = true
			s.CertUntil, s.CertIssuer = certInfo(s.CertPath)
		}
		for _, l := range s.Locations {
			if l.ProxyPass != "" {
				s.Upstreams = append(s.Upstreams, resolveUpstream(l.ProxyPass, upstreams, ports)...)
			}
		}
		switch {
		case len(s.Upstreams) > 0:
			s.Status = "ok"
			for _, u := range s.Upstreams {
				if u.Local && !u.Listening {
					s.Status = "broken"
				}
			}
		case s.Redirect != "":
			s.Status = "redirect"
		default:
			s.Status = "static"
		}
		s.Domain = names[0]
		s.Aliases = names[1:]
		rep.Sites = append(rep.Sites, s)
	}
	// Merge :80 redirect blocks into their :443 twin.
	rep.Sites = mergeSites(rep.Sites)
	return rep
}

func mergeSites(in []Site) []Site {
	by := map[string]int{}
	var out []Site
	for _, s := range in {
		if i, ok := by[s.Domain]; ok {
			o := &out[i]
			o.Listen = append(o.Listen, s.Listen...)
			if o.Status == "redirect" && s.Status != "redirect" {
				l, r := o.Listen, o.Redirect
				*o = s
				o.Listen, o.Redirect = l, r
			}
			continue
		}
		by[s.Domain] = len(out)
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Domain < out[j].Domain })
	return out
}

func NginxTest() (string, bool) {
	if !Has("nginx") {
		return "nginx is not installed", false
	}
	return Combined(20*time.Second, "nginx", "-t")
}

func NginxReload() (string, error) {
	out, ok := NginxTest()
	if !ok {
		return out, errors.New("config test failed, not reloading")
	}
	o2, ok := Combined(30*time.Second, "systemctl", "reload", "nginx")
	if !ok {
		return o2, errors.New(firstLine(o2))
	}
	return out, nil
}
