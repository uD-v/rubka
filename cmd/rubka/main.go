// Command rubka is a self-hosted control panel for VPS servers:
// systemd services, logs, files, nginx domains and a web terminal.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"

	"github.com/uD-v/rubka/internal/auth"
	"github.com/uD-v/rubka/internal/config"
	"github.com/uD-v/rubka/internal/server"
)

// Set by the release build: -ldflags "-X main.version=v0.1.0"
var (
	version = "dev"
	repo    = "uD-v/rubka"
)

const usage = `rubka — VPS control panel

Usage:
  rubka serve                 run the panel (used by rubka.service)
  rubka init [flags]          create config and the admin user (prints password + 2FA QR)
  rubka passwd <user>         set a new random password for a user
  rubka totp <user> [-off]    regenerate (or disable) 2FA for a user
  rubka logout-all            revoke every active session
  rubka update [-check]       update to the latest GitHub release
  rubka version

Common flags:
  -config path                config file (default /etc/rubka/config.json)
`

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "serve":
		err = cmdServe(args)
	case "init":
		err = cmdInit(args)
	case "passwd":
		err = cmdPasswd(args)
	case "totp":
		err = cmdTOTP(args)
	case "logout-all":
		err = cmdLogoutAll(args)
	case "update":
		err = cmdUpdate(args)
	case "version", "-v", "--version":
		fmt.Println("rubka", version)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", cmd, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultPath, "config file")
	_ = fs.Parse(args)
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	srv, err := server.New(cfg, version)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return srv.Run(ctx)
}

func cmdInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultPath, "config file")
	domain := fs.String("domain", "", "domain the panel is served on")
	listen := fs.String("listen", "", "listen address (default 127.0.0.1:9000)")
	username := fs.String("user", "admin", "admin username")
	serverName := fs.String("server-name", "", "name shown in the UI (default hostname)")
	allow := fs.String("allow", "", "comma-separated CIDRs allowed to reach the panel")
	termUser := fs.String("terminal-user", "", "run web terminal as this user (default root)")
	no2fa := fs.Bool("no-2fa", false, "do not enable two-factor authentication")
	_ = fs.Parse(args)

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		cfg = config.Default()
	}
	if *domain != "" {
		cfg.Domain = *domain
	}
	if *listen != "" {
		cfg.Listen = *listen
	}
	if *serverName != "" {
		cfg.ServerName = *serverName
	}
	if *allow != "" {
		cfg.AllowedCIDRs = nil
		for _, c := range strings.Split(*allow, ",") {
			if c = strings.TrimSpace(c); c != "" {
				cfg.AllowedCIDRs = append(cfg.AllowedCIDRs, c)
			}
		}
	}
	if *termUser != "" {
		cfg.TerminalUser = *termUser
	}
	if err := cfg.Save(*cfgPath); err != nil {
		return err
	}
	// validate what we wrote
	if cfg, err = config.Load(*cfgPath); err != nil {
		return err
	}
	st, err := auth.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	if _, exists := st.User(*username); exists {
		fmt.Printf("User %q already exists — keeping it. Use `rubka passwd %s` to reset the password.\n", *username, *username)
		return nil
	}
	pw := auth.RandomPassword()
	secret := ""
	if !*no2fa {
		secret = auth.NewTOTPSecret()
	}
	if err := st.SetUser(*username, pw, secret); err != nil {
		return err
	}
	printCredentials(cfg, *username, pw, secret)
	return nil
}

func printCredentials(cfg *config.Config, user, pw, secret string) {
	url := "http://" + cfg.Listen
	if cfg.Domain != "" {
		url = "https://" + cfg.Domain
	}
	fmt.Println()
	fmt.Println("  ┌──────────────────────────────────────────────")
	fmt.Println("  │  rubka is ready")
	fmt.Println("  │")
	fmt.Println("  │  URL       ", url)
	fmt.Println("  │  Username  ", user)
	if pw != "" {
		fmt.Println("  │  Password  ", pw)
	}
	fmt.Println("  └──────────────────────────────────────────────")
	if secret != "" {
		printTOTP(cfg, user, secret)
	}
	fmt.Println()
}

func printTOTP(cfg *config.Config, user, secret string) {
	issuer := "rubka"
	if cfg.ServerName != "" {
		issuer = "rubka " + cfg.ServerName
	}
	uri := auth.TOTPURI(secret, user, issuer)
	fmt.Println()
	fmt.Println("  Two-factor authentication — scan with Google Authenticator, 2FAS, Aegis, 1Password…")
	if path, err := exec.LookPath("qrencode"); err == nil {
		c := exec.Command(path, "-t", "ANSIUTF8", "-m", "2", uri)
		c.Stdout = os.Stdout
		_ = c.Run()
	}
	fmt.Println("  Secret (manual entry):", secret)
	fmt.Println("  URI:", uri)
}

func openStore(cfgPath string) (*config.Config, *auth.Store, error) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return nil, nil, err
	}
	st, err := auth.Open(cfg.DataDir)
	return cfg, st, err
}

func cmdPasswd(args []string) error {
	fs := flag.NewFlagSet("passwd", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultPath, "config file")
	_ = fs.Parse(args)
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: rubka passwd <user>")
	}
	cfg, st, err := openStore(*cfgPath)
	if err != nil {
		return err
	}
	u, ok := st.User(fs.Arg(0))
	if !ok {
		return fmt.Errorf("no such user %q", fs.Arg(0))
	}
	pw := auth.RandomPassword()
	if err := st.SetUser(u.Username, pw, u.TOTPSecret); err != nil {
		return err
	}
	printCredentials(cfg, u.Username, pw, "")
	fmt.Println("  All sessions of this user were signed out.")
	return nil
}

func cmdTOTP(args []string) error {
	fs := flag.NewFlagSet("totp", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultPath, "config file")
	off := fs.Bool("off", false, "disable 2FA")
	// allow flags after the username
	var rest []string
	for _, a := range args {
		if a == "-off" || a == "--off" {
			*off = true
		} else {
			rest = append(rest, a)
		}
	}
	_ = fs.Parse(rest)
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: rubka totp <user> [-off]")
	}
	cfg, st, err := openStore(*cfgPath)
	if err != nil {
		return err
	}
	u, ok := st.User(fs.Arg(0))
	if !ok {
		return fmt.Errorf("no such user %q", fs.Arg(0))
	}
	secret := ""
	if !*off {
		secret = auth.NewTOTPSecret()
	}
	if err := st.SetUser(u.Username, "", secret); err != nil {
		return err
	}
	if *off {
		fmt.Println("2FA disabled for", u.Username)
		return nil
	}
	printTOTP(cfg, u.Username, secret)
	return nil
}

func cmdLogoutAll(args []string) error {
	fs := flag.NewFlagSet("logout-all", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultPath, "config file")
	_ = fs.Parse(args)
	_, st, err := openStore(*cfgPath)
	if err != nil {
		return err
	}
	if err := st.RevokeAll(); err != nil {
		return err
	}
	fmt.Println("All sessions revoked. Restart rubka to drop open terminals: systemctl restart rubka")
	return nil
}
