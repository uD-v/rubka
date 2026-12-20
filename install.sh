#!/usr/bin/env bash
# rubka installer — https://github.com/uD-v/rubka
#
#   curl -fsSL https://raw.githubusercontent.com/uD-v/rubka/main/install.sh | sudo bash
#
# Flags (all optional; you will be asked for anything missing):
#   --domain panel.example.com   domain the panel will live on
#   --email you@example.com      email for Let's Encrypt (expiry notices)
#   --user admin                 admin username (default: admin)
#   --allow 1.2.3.4,10.0.0.0/8   only these IPs/CIDRs may open the panel
#   --no-domain                  no nginx/TLS: listen on 127.0.0.1:9000 only
#                                (reach it through Tailscale or an SSH tunnel)
#   --terminal-user deploy       run the web terminal as this user (default root)
#   --version v0.1.0             install a specific release (default: latest)
#   --binary ./rubka             install a local binary instead of downloading
#   --yes                        don't ask questions; fail if something is missing
#   --update                     update an existing install to the latest release
#   --uninstall [--purge]        remove rubka (--purge also deletes /var/lib/rubka)
set -Eeuo pipefail

REPO="${RUBKA_REPO:-uD-v/rubka}"
BIN=/usr/local/bin/rubka
CONF_DIR=/etc/rubka
DATA_DIR=/var/lib/rubka
UNIT=/etc/systemd/system/rubka.service
LISTEN=127.0.0.1:9000

DOMAIN="" EMAIL="" ADMIN="admin" ALLOW="" NO_DOMAIN=0 TERM_USER="" RUBKA_VERSION="" LOCAL_BIN="" YES=0 MODE=install PURGE=0

# ---------- output ----------
if [[ -t 1 ]]; then
  B=$'\e[1m' D=$'\e[2m' R=$'\e[31m' G=$'\e[32m' Y=$'\e[33m' A=$'\e[38;5;215m' N=$'\e[0m'
else
  B="" D="" R="" G="" Y="" A="" N=""
fi
step() { printf '\n%s▸ %s%s\n' "$A$B" "$*" "$N"; }
ok()   { printf '  %s✓%s %s\n' "$G" "$N" "$*"; }
warn() { printf '  %s!%s %s\n' "$Y" "$N" "$*"; }
die()  { printf '\n%s✗ %s%s\n\n' "$R$B" "$*" "$N" >&2; exit 1; }
trap 'die "failed at line $LINENO: $BASH_COMMAND"' ERR

ask() { # ask VAR "Question" [default]
  local __var=$1 __q=$2 __def=${3:-} __ans=""
  if (( YES )) || [[ ! -r /dev/tty ]]; then
    [[ -n $__def ]] && { printf -v "$__var" '%s' "$__def"; return; }
    die "missing value for: $__q (pass it as a flag)"
  fi
  if [[ -n $__def ]]; then read -r -p "  $__q [$__def]: " __ans </dev/tty || true; else read -r -p "  $__q: " __ans </dev/tty || true; fi
  printf -v "$__var" '%s' "${__ans:-$__def}"
}
confirm() { # confirm "Question" → 0 yes / 1 no
  (( YES )) && return 0
  [[ -r /dev/tty ]] || return 0
  local a; read -r -p "  $1 [y/N]: " a </dev/tty || true
  [[ $a =~ ^[YyТтДд] ]]
}

# ---------- args ----------
while [[ $# -gt 0 ]]; do
  case $1 in
    --domain) DOMAIN=$2; shift 2 ;;
    --email) EMAIL=$2; shift 2 ;;
    --user) ADMIN=$2; shift 2 ;;
    --allow) ALLOW=$2; shift 2 ;;
    --no-domain) NO_DOMAIN=1; shift ;;
    --terminal-user) TERM_USER=$2; shift 2 ;;
    --version) RUBKA_VERSION=$2; shift 2 ;;
    --binary) LOCAL_BIN=$2; shift 2 ;;
    --yes|-y) YES=1; shift ;;
    --update) MODE=update; shift ;;
    --uninstall) MODE=uninstall; shift ;;
    --purge) PURGE=1; shift ;;
    -h|--help) sed -n '2,22p' "$0"; exit 0 ;;
    *) die "unknown option: $1" ;;
  esac
done

[[ $EUID -eq 0 ]] || die "run as root: curl -fsSL … | sudo bash"
command -v systemctl >/dev/null || die "systemd is required"

# ---------- uninstall ----------
if [[ $MODE == uninstall ]]; then
  step "Removing rubka"
  systemctl disable --now rubka 2>/dev/null || true
  rm -f "$UNIT" "$BIN" "$BIN.old" "$BIN.new"
  systemctl daemon-reload
  rm -f /etc/nginx/sites-enabled/rubka.conf /etc/nginx/sites-available/rubka.conf /etc/nginx/conf.d/rubka.conf
  if command -v nginx >/dev/null && nginx -t >/dev/null 2>&1; then systemctl reload nginx || true; fi
  rm -rf "$CONF_DIR"
  if (( PURGE )); then rm -rf "$DATA_DIR"; ok "data removed"; else ok "kept $DATA_DIR (backups, audit log) — delete it yourself or use --purge"; fi
  ok "rubka removed. Certificates stay in /etc/letsencrypt; remove with: certbot delete"
  exit 0
fi

# ---------- platform ----------
case $(uname -m) in
  x86_64|amd64) ARCH=amd64 ;;
  aarch64|arm64) ARCH=arm64 ;;
  *) die "unsupported CPU architecture: $(uname -m)" ;;
esac
if command -v apt-get >/dev/null; then PM=apt
elif command -v dnf >/dev/null; then PM=dnf
else PM=""; fi

pkg_install() {
  [[ $# -eq 0 ]] && return
  case $PM in
    apt) DEBIAN_FRONTEND=noninteractive apt-get install -y -qq "$@" >/dev/null ;;
    dnf) dnf install -y -q "$@" >/dev/null ;;
    *) die "install these packages manually: $*" ;;
  esac
}

# ---------- download ----------
fetch_release() {
  local tag=$RUBKA_VERSION tmp asset want got json
  if [[ -n $LOCAL_BIN ]]; then
    install -m 0755 "$LOCAL_BIN" "$BIN.new"; mv -f "$BIN.new" "$BIN"
    ok "installed local binary $LOCAL_BIN"; return
  fi
  if [[ -z $tag ]]; then
    json=$(curl -fsSL "https://api.github.com/repos/$REPO/releases/latest") || die "cannot reach GitHub releases for $REPO (no release published yet?)"
    tag=$(sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' <<< "$json" | head -n1)
    [[ -n $tag ]] || die "no releases published in $REPO yet"
  fi
  asset="rubka_linux_${ARCH}.tar.gz"
  tmp=$(mktemp -d)
  curl -fsSL -o "$tmp/$asset" "https://github.com/$REPO/releases/download/$tag/$asset" || die "download failed: $asset ($tag)"
  curl -fsSL -o "$tmp/checksums.txt" "https://github.com/$REPO/releases/download/$tag/checksums.txt" || die "download failed: checksums.txt"
  want=$(awk -v f="$asset" '$2==f || $2=="*"f {print $1}' "$tmp/checksums.txt")
  got=$(sha256sum "$tmp/$asset" | cut -d' ' -f1)
  [[ -n $want && $want == "$got" ]] || die "checksum mismatch for $asset"
  tar -xzf "$tmp/$asset" -C "$tmp" rubka
  install -m 0755 "$tmp/rubka" "$BIN.new"
  [[ -f $BIN ]] && cp -f "$BIN" "$BIN.old"
  mv -f "$BIN.new" "$BIN"
  rm -rf "$tmp"
  ok "rubka $tag ($ARCH) → $BIN"
}

if [[ $MODE == update ]]; then
  [[ -x $BIN ]] || die "rubka is not installed"
  step "Updating rubka"
  if [[ -n $LOCAL_BIN || -n $RUBKA_VERSION ]]; then
    fetch_release
    systemctl restart rubka
  else
    "$BIN" update
  fi
  ok "done — $("$BIN" version)"
  exit 0
fi

printf '\n%s  rubka%s — VPS control panel %sby μDev%s\n' "$A$B" "$N" "$D" "$N"

# ---------- questions ----------
step "Setup"
if [[ -f $CONF_DIR/config.json ]]; then
  warn "rubka is already installed here. Re-running keeps users and config; use --update to only update the binary."
fi
if (( ! NO_DOMAIN )) && [[ -z $DOMAIN ]]; then
  ask DOMAIN "Domain for the panel (e.g. panel.example.com, empty = no domain)" ""  || true
  [[ -z $DOMAIN ]] && NO_DOMAIN=1
fi
DOMAIN=${DOMAIN,,}
if (( ! NO_DOMAIN )); then
  [[ $DOMAIN =~ ^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$ ]] || die "invalid domain: $DOMAIN"
  [[ -n $EMAIL ]] || ask EMAIL "Email for Let's Encrypt (empty = none)" "-"
  [[ $EMAIL == "-" ]] && EMAIL=""
fi
if [[ -z $ALLOW ]] && (( ! YES )) && (( ! NO_DOMAIN )) && [[ -r /dev/tty ]]; then
  echo "  The panel gives root access. You can limit who can even open the login page."
  ask ALLOW "Allowed IPs/CIDRs, comma-separated (empty = anyone, 2FA still required)" "-"
  [[ $ALLOW == "-" ]] && ALLOW=""
fi

# ---------- conflicts / DNS ----------
if (( ! NO_DOMAIN )); then
  for other in apache2 httpd caddy traefik; do
    if systemctl is-active --quiet "$other" 2>/dev/null; then
      die "$other is running on this server. rubka's installer uses nginx; put the panel behind $other yourself and run with --no-domain."
    fi
  done
  step "Checking DNS"
  command -v curl >/dev/null || pkg_install curl
  PUBLIC_IP=$(curl -4 -fsS --max-time 6 https://api.ipify.org 2>/dev/null || curl -4 -fsS --max-time 6 https://ifconfig.me 2>/dev/null || true)
  DNS_IPS=$(getent ahostsv4 "$DOMAIN" 2>/dev/null | awk '{print $1}' | sort -u | tr '\n' ' ' || true)
  if [[ -z $DNS_IPS ]]; then
    warn "$DOMAIN does not resolve yet. Add an A record → ${PUBLIC_IP:-<server IP>}"
    confirm "Continue anyway? (the certificate step will fail until DNS works)" || die "fix DNS and run the installer again"
  elif [[ -n $PUBLIC_IP && " $DNS_IPS " != *" $PUBLIC_IP "* ]]; then
    warn "$DOMAIN points to $DNS_IPS but this server is $PUBLIC_IP"
    warn "if you use Cloudflare proxy (orange cloud), set it to DNS-only for the first certificate"
    confirm "Continue anyway?" || die "fix DNS and run the installer again"
  else
    ok "$DOMAIN → $PUBLIC_IP"
  fi
fi

# ---------- packages ----------
step "Installing packages"
[[ $PM == apt ]] && { apt-get update -qq >/dev/null || warn "apt-get update failed, continuing"; }
need=()
for p in curl tar tmux qrencode; do command -v "$p" >/dev/null || need+=("$p"); done
if (( ! NO_DOMAIN )); then
  command -v nginx >/dev/null || need+=(nginx)
  command -v certbot >/dev/null || need+=(certbot python3-certbot-nginx)
fi
pkg_install "${need[@]}"
ok "${need[*]:-nothing new needed}"

# ---------- binary ----------
step "Downloading rubka"
fetch_release

# ---------- config + admin ----------
step "Creating admin user"
init_args=(init -config "$CONF_DIR/config.json" -user "$ADMIN" -listen "$LISTEN")
(( NO_DOMAIN )) || init_args+=(-domain "$DOMAIN")
[[ -n $ALLOW ]] && init_args+=(-allow "$ALLOW")
[[ -n $TERM_USER ]] && init_args+=(-terminal-user "$TERM_USER")
CREDS=$("$BIN" "${init_args[@]}")
chmod 700 "$DATA_DIR" 2>/dev/null || true
ok "config: $CONF_DIR/config.json"

# ---------- systemd ----------
step "Starting rubka.service"
cat > "$UNIT" <<EOF
[Unit]
Description=rubka VPS control panel
Documentation=https://github.com/$REPO
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=$BIN serve -config $CONF_DIR/config.json
Restart=always
RestartSec=2
# keep tmux sessions and running updates alive when the panel restarts
KillMode=process
Environment=HOME=/root

[Install]
WantedBy=multi-user.target
EOF
systemctl daemon-reload
systemctl enable --now rubka >/dev/null 2>&1
systemctl restart rubka
sleep 1
systemctl is-active --quiet rubka || { journalctl -u rubka -n 20 --no-pager; die "rubka.service failed to start"; }
ok "running on $LISTEN"

# ---------- nginx + TLS ----------
if (( ! NO_DOMAIN )); then
  step "Configuring nginx for $DOMAIN"
  if [[ -d /etc/nginx/sites-available ]]; then
    SITE=/etc/nginx/sites-available/rubka.conf
    LINK=/etc/nginx/sites-enabled/rubka.conf
  else
    SITE=/etc/nginx/conf.d/rubka.conf
    LINK=""
  fi
  allow_rules=""
  if [[ -n $ALLOW ]]; then
    IFS=',' read -ra cidrs <<< "$ALLOW"
    for c in "${cidrs[@]}"; do c=${c// /}; [[ -n $c ]] && allow_rules+="        allow $c;"$'\n'; done
    allow_rules+="        deny all;"
  fi
  cat > "$SITE" <<EOF
# managed by rubka installer
map \$http_upgrade \$rubka_connection_upgrade {
    default upgrade;
    ''      close;
}

server {
    listen 80;
    listen [::]:80;
    server_name $DOMAIN;

    client_max_body_size 20m;

    location / {
$allow_rules
        proxy_pass http://$LISTEN;
        proxy_http_version 1.1;
        proxy_set_header Host \$host;
        proxy_set_header X-Real-IP \$remote_addr;
        proxy_set_header X-Forwarded-For \$proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto \$scheme;
        proxy_set_header Upgrade \$http_upgrade;
        proxy_set_header Connection \$rubka_connection_upgrade;
        proxy_read_timeout 1h;
        proxy_send_timeout 1h;
        proxy_buffering off;
    }
}
EOF
  [[ -n $LINK ]] && ln -sf "$SITE" "$LINK"
  systemctl enable --now nginx >/dev/null 2>&1 || true
  nginx -t >/dev/null 2>&1 || { nginx -t; die "nginx config test failed"; }
  systemctl reload nginx
  ok "nginx site: $SITE"

  if command -v ufw >/dev/null && [[ $(ufw status 2>/dev/null) == *"Status: active"* ]]; then
    ufw allow 80/tcp >/dev/null; ufw allow 443/tcp >/dev/null; ok "ufw: opened 80 and 443"
  fi

  step "Getting a TLS certificate"
  cb=(certbot --nginx -d "$DOMAIN" --non-interactive --agree-tos --redirect --keep-until-expiring)
  if [[ -n $EMAIL ]]; then cb+=(-m "$EMAIL"); else cb+=(--register-unsafely-without-email); fi
  # another certbot (e.g. certbot.timer renewing) holds the lock: wait for it
  for _ in $(seq 1 30); do
    pgrep -x certbot >/dev/null || break
    printf '  %s…%s waiting for another certbot run to finish\n' "$D" "$N"
    sleep 5
  done
  if "${cb[@]}" >/tmp/rubka-certbot.log 2>&1; then
    ok "https://$DOMAIN (auto-renews via certbot.timer)"
    URL="https://$DOMAIN"
  else
    tail -n 15 /tmp/rubka-certbot.log | sed 's/^/    /'
    warn "certificate failed — the panel is on plain HTTP for now"
    warn "fix DNS/firewall, then run: certbot --nginx -d $DOMAIN --redirect"
    URL="http://$DOMAIN"
  fi
else
  URL="http://$LISTEN (local only)"
fi

# ---------- done ----------
step "Done"
if [[ $CREDS == *"already exists"* ]]; then
  echo "  $CREDS"
  echo "  Open $URL and sign in with your existing account."
else
  printf '%s\n' "$CREDS" | sed "s#http://$LISTEN#$URL#"
  echo "  ${B}Save the password and scan the QR code now — they are shown only once.${N}"
fi
if (( NO_DOMAIN )); then
  echo
  echo "  Reach the panel through an SSH tunnel from your computer:"
  echo "    ssh -L 9000:127.0.0.1:9000 root@<server>   then open http://localhost:9000"
  echo "  or through Tailscale: tailscale serve --bg 9000"
fi
echo
echo "  ${D}Useful: rubka passwd $ADMIN · rubka totp $ADMIN · rubka update · journalctl -u rubka -f${N}"
echo
