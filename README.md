<p align="center">
  <img src="web/static/favicon.svg" width="56" alt="rubka logo">
</p>

<h1 align="center">rubka</h1>

<p align="center">A small web panel for your own VPS: systemd services, logs, files, nginx domains and a terminal that works on a phone.</p>

<p align="center"><a href="README.uk.md">Українською</a></p>

![Domains page](docs/screenshots/domains.png)

rubka is one Go binary with the UI built in. You install it on the server, open a domain in the browser and manage the bots and web apps running there without an SSH client. It is written for people who keep a few Telegram bots, APIs and sites on one or two VPSes and are tired of doing everything through MobaXterm.

## What it does

- Lists the services you created in `/etc/systemd/system` and hides the 200-odd units that came with the OS (a toggle shows them all). Start, stop, restart, enable and disable from the list or the service page.
- Shows journald logs live over a WebSocket, with priority, time range and grep filters. Every service page has its own log tab.
- Opens and edits any file on the server in a code editor. Before each save rubka copies the old version to `/var/lib/rubka/backups`, and deleted files go to a trash folder. Saving a file under `/etc/nginx` runs `nginx -t`; saving a unit file runs `systemd-analyze verify`.
- Reads `nginx -T`, finds every `server_name` and follows `proxy_pass` to the port, the process listening on it and the systemd unit that owns the process. You see `bot.example.com → nginx :443 → 127.0.0.1:8080 → pid 4821 → mybot.service`, plus certificate expiry and upstreams where nothing is listening.
- CPU, memory, disk and network on the dashboard, refreshed every few seconds.
- A terminal in the browser (xterm.js on top of tmux). Sessions survive a closed tab or a dropped mobile connection. On touch screens a key bar adds Esc, Tab, sticky Ctrl and Alt, arrows, ^C, ^D, ^Z, ^R and the symbols that are awkward on a phone keyboard.
- Sign-in with a password and a TOTP code, lockout after 5 failed attempts, an optional IP allowlist and an audit log of every change made through the panel.

| Files | Terminal | Phone |
|---|---|---|
| ![Files](docs/screenshots/files.png) | ![Terminal](docs/screenshots/terminal.png) | ![Phone](docs/screenshots/mobile.png) |

## Install

You need a VPS running Ubuntu or Debian with systemd, root access, and a domain (or subdomain) whose A record points at the server. Ports 80 and 443 should be open.

```bash
curl -fsSL https://raw.githubusercontent.com/uD-v/rubka/main/install.sh | sudo bash
```

The installer asks for the domain, an email for Let's Encrypt and, optionally, which IPs may open the panel. Then it:

1. checks that the domain resolves to this server,
2. installs nginx, certbot, tmux and qrencode if they are missing,
3. downloads the release binary for your CPU and verifies its SHA-256,
4. creates the admin user and prints the password and a QR code for your authenticator app,
5. starts `rubka.service` on `127.0.0.1:9000`,
6. adds an nginx site for the panel's domain (your other sites are not touched) and gets a certificate with `certbot --nginx`.

The password and QR code are printed once, so save them before closing the terminal.

To skip the questions, pass everything as flags:

```bash
curl -fsSL https://raw.githubusercontent.com/uD-v/rubka/main/install.sh | sudo bash -s -- \
  --domain panel.example.com --email you@example.com --allow 203.0.113.7 --yes
```

If you would rather read the script first:

```bash
curl -fsSLO https://raw.githubusercontent.com/uD-v/rubka/main/install.sh
less install.sh
sudo bash install.sh
```

### Without a domain

With `--no-domain` rubka listens only on `127.0.0.1:9000` and the installer leaves nginx alone. Reach it through an SSH tunnel:

```bash
ssh -L 9000:127.0.0.1:9000 root@your-server
# then open http://localhost:9000
```

or through Tailscale with `tailscale serve --bg 9000`. This is also the way to go if the server already runs Apache, Caddy or Traefik on ports 80 and 443; the installer stops when it finds one of them.

## Everyday commands

```bash
rubka passwd admin        # new random password, signs the user out everywhere
rubka totp admin          # new 2FA secret and QR code
rubka totp admin -off     # turn 2FA off for this user
rubka logout-all          # revoke all sessions
rubka update              # install the latest release, roll back if it fails to start
rubka version
journalctl -u rubka -f    # the panel's own logs
```

Update or remove with the installer:

```bash
curl -fsSL https://raw.githubusercontent.com/uD-v/rubka/main/install.sh | sudo bash -s -- --update
curl -fsSL https://raw.githubusercontent.com/uD-v/rubka/main/install.sh | sudo bash -s -- --uninstall
```

`--uninstall` keeps `/var/lib/rubka` (backups and the audit log) unless you add `--purge`.

## Configuration

`/etc/rubka/config.json`:

```json
{
  "listen": "127.0.0.1:9000",
  "domain": "panel.example.com",
  "data_dir": "/var/lib/rubka",
  "server_name": "prod-fra-1",
  "allowed_cidrs": ["203.0.113.7", "100.64.0.0/10"],
  "terminal_user": "",
  "session_hours": 12,
  "trust_proxy_headers": true
}
```

`server_name` is the label in the sidebar (the hostname by default). `allowed_cidrs` blocks every other address before the login page loads. `terminal_user` runs the web terminal as that user instead of root. After editing, run `systemctl restart rubka`.

## Security

The panel can do anything root can do, so treat its login like an SSH key.

- Keep 2FA on. The installer enables it by default.
- If your IP is static, or you use Tailscale or a VPN, set `--allow`. nginx and rubka both refuse other addresses.
- rubka listens on loopback only. nginx terminates TLS and passes the client IP in `X-Real-IP`.
- Sessions use an HttpOnly, SameSite=Strict cookie. Write requests also need a custom header and a same-origin `Origin`, and WebSocket upgrades check `Origin`.
- Five failed sign-ins from one IP lock it out for 15 minutes.
- Sign-ins, service actions, file writes, deletions and terminal sessions go to `/var/lib/rubka/audit.log`, which you can read in the panel under Account → Audit log.

## How it finds things

Custom services are regular files directly in `/etc/systemd/system`. Symlinks there (the ones `systemctl enable` creates) and units in `/usr/lib/systemd/system` count as system units.

Ports come from `/proc/net/tcp` and `/proc/net/tcp6`. rubka matches each listening socket to a PID through `/proc/<pid>/fd`, then reads the unit name from `/proc/<pid>/cgroup`. Domains come from `nginx -T`, including `upstream` blocks and unix sockets. Certificate dates are read from the files named in `ssl_certificate`.

Caddy and Traefik configs are not parsed yet.

## Development

Requires Go 1.24. The UI is plain JavaScript modules in `web/static` with no build step, embedded into the binary with `go:embed`.

```bash
make dev     # builds, creates ./dev/config.json and an admin user, serves on 127.0.0.1:9000
make test    # gofmt, go vet, go test
make build   # dist/rubka
```

Most features need root and a systemd host. A throwaway VM works well for that.

Every push to `main` publishes the next patch release (v0.1.1, v0.1.2, and so on). GitHub Actions builds `linux/amd64` and `linux/arm64`, writes `checksums.txt` and attaches them to the release that `install.sh` and `rubka update` download from. Commits that only change Markdown or `docs/` are skipped, and so is a commit with `[skip release]` in its message. To move to a new minor or major version, push that tag yourself, for example `v0.2.0`; later pushes continue from it.

## Credits

Made by [μDev](https://mudev.agency). The UI uses [xterm.js](https://xtermjs.org), [CodeMirror 5](https://codemirror.net/5/) and the [Geist](https://vercel.com/font) typeface; their licenses are in `web/static/vendor`.

MIT license.
