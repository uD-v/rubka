// Package config loads and saves rubka's configuration file.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
)

const DefaultPath = "/etc/rubka/config.json"

type Config struct {
	// Listen is the address the HTTP server binds to. The installer puts nginx
	// in front of it, so it should stay on loopback.
	Listen string `json:"listen"`
	// Domain the panel is served on (informational, used for Origin checks).
	Domain string `json:"domain"`
	// DataDir keeps users, sessions, backups, trash and the audit log.
	DataDir string `json:"data_dir"`
	// ServerName is shown in the UI. Defaults to the hostname.
	ServerName string `json:"server_name"`
	// AllowedCIDRs restricts which client IPs may reach the panel at all.
	// Empty means everyone (login + 2FA still required).
	AllowedCIDRs []string `json:"allowed_cidrs"`
	// TerminalUser runs web terminal shells as this user. Empty means root.
	TerminalUser string `json:"terminal_user"`
	// SessionHours is the lifetime of a normal session.
	SessionHours int `json:"session_hours"`
	// TrustProxyHeaders makes rubka read X-Real-IP / X-Forwarded-Proto from
	// loopback peers (nginx). Keep true when running behind the installer's nginx.
	TrustProxyHeaders bool `json:"trust_proxy_headers"`

	path string
	nets []*net.IPNet
}

func Default() *Config {
	host, _ := os.Hostname()
	return &Config{
		Listen:            "127.0.0.1:9000",
		DataDir:           "/var/lib/rubka",
		ServerName:        host,
		SessionHours:      12,
		TrustProxyHeaders: true,
	}
}

func Load(path string) (*Config, error) {
	c := Default()
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("config %s not found (run `rubka init` first)", path)
		}
		return nil, err
	}
	if err := json.Unmarshal(b, c); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	c.path = path
	if c.ServerName == "" {
		c.ServerName, _ = os.Hostname()
	}
	if c.SessionHours <= 0 {
		c.SessionHours = 12
	}
	for _, s := range c.AllowedCIDRs {
		_, n, err := net.ParseCIDR(s)
		if err != nil {
			ip := net.ParseIP(s)
			if ip == nil {
				return nil, fmt.Errorf("allowed_cidrs: bad entry %q", s)
			}
			bits := 32
			if ip.To4() == nil {
				bits = 128
			}
			n = &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)}
		}
		c.nets = append(c.nets, n)
	}
	return c, nil
}

func (c *Config) Save(path string) error {
	if path == "" {
		path = c.path
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// IPAllowed reports whether ip may access the panel.
func (c *Config) IPAllowed(ip net.IP) bool {
	if len(c.nets) == 0 {
		return true
	}
	if ip == nil {
		return false
	}
	for _, n := range c.nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func (c *Config) Path(elem ...string) string {
	return filepath.Join(append([]string{c.DataDir}, elem...)...)
}
