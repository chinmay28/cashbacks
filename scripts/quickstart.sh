#!/usr/bin/env bash
#
# Cashbacks: Linux quick-start installer (Ubuntu / Debian / Raspberry Pi OS).
#
# One command, run as root, installs the server as a hardened systemd service:
#
#   curl -fsSL https://raw.githubusercontent.com/chinmay28/cashbacks/main/scripts/quickstart.sh | sudo bash
#
# and the same command with a flag takes it away again, keeping the data:
#
#   curl -fsSL https://raw.githubusercontent.com/chinmay28/cashbacks/main/scripts/quickstart.sh | sudo bash -s -- --uninstall
#
# Two ways to get the binary; CASHBACKS_INSTALL picks one:
#
#   source   (default) clone the repository and build it here. Needs Go at
#            build time (installed if missing); works on any architecture and
#            can track any branch, tag or commit.
#   release  download the prebuilt static binary from a GitHub release. No
#            toolchain and no source tree: seconds on a Raspberry Pi.
#
#            curl -fsSL …/quickstart.sh | sudo CASHBACKS_INSTALL=release bash
#
# Both leave the same thing: one static binary with the dashboard embedded, at
# $PREFIX/bin/cashbacksd, run by the same systemd unit over the same data.
#
# Re-run it any time to upgrade in place. It is careful with what it finds:
#
#   * Idempotent. A re-run swaps in newer code; it never touches the data, the
#     API token or the settings file.
#   * The database lives outside the source tree ($DATA_DIR).
#   * The new binary is built or downloaded while the old one keeps serving.
#     If that fails, the running service is left alone.
#   * An upgrade stops the service, copies the database (and its WAL files) to
#     a dated backup, then swaps the binary in.
#   * After the restart it polls /api/v1/health. An unhealthy upgrade is
#     rolled back: the previous binary and the pre-upgrade database are put
#     back and the service restarted.
#   * Schema changes are applied by the server's numbered migrations at start.
#
# On a first install it makes the API token, stores it in $ENV_FILE (mode
# 0600, root only) and prints it once. The token is what the dashboard, the
# browser extension and the phone app ask for. The file is also where the
# optional secrets go (ntfy, SimpleFIN); see deploy/cashbacks.env.example.
#
# Settings, all optional:
#
#   CASHBACKS_INSTALL   source | release        where the binary comes from (default: source)
#   CASHBACKS_REPO      git URL                 (default: https://github.com/chinmay28/cashbacks.git)
#   CASHBACKS_REF       branch, tag or commit   (default: main; source mode)
#   CASHBACKS_RELEASE   latest | <tag>          (default: latest; release mode)
#   CASHBACKS_USER      service user            (default: cashbacks)
#   CASHBACKS_PREFIX    install prefix          (default: /opt/cashbacks)
#   CASHBACKS_DATA_DIR  database and backups    (default: /var/lib/cashbacks)
#   CASHBACKS_ENV_FILE  token and secrets       (default: /etc/cashbacks/env)
#   CASHBACKS_ZONE      your time zone          (default: this machine's)
#   PORT                port to listen on       (default: 8484)
#   HOST                address to listen on    (default: 0.0.0.0; name a private address to narrow it)
#   INSTALL_GO          auto | never            install Go if missing or old (default: auto; source mode)
#   BACKUP_KEEP         pre-upgrade backups kept (default: 10)
#
set -euo pipefail

if [ -t 1 ]; then
  C_BLUE=$'\033[1;34m'; C_GREEN=$'\033[1;32m'; C_YELLOW=$'\033[1;33m'
  C_RED=$'\033[1;31m'; C_DIM=$'\033[2m'; C_OFF=$'\033[0m'
else
  C_BLUE=''; C_GREEN=''; C_YELLOW=''; C_RED=''; C_DIM=''; C_OFF=''
fi
log()  { printf '%s==>%s %s\n' "$C_BLUE" "$C_OFF" "$*"; }
ok()   { printf '%s ok %s %s\n' "$C_GREEN" "$C_OFF" "$*"; }
warn() { printf '%swarn%s %s\n' "$C_YELLOW" "$C_OFF" "$*" >&2; }
die()  { printf '%serr %s %s\n' "$C_RED" "$C_OFF" "$*" >&2; exit 1; }
step() { printf '\n%s%s%s\n' "$C_DIM" "$*" "$C_OFF"; }

[ "$(id -u)" -eq 0 ] || die "Run as root: curl -fsSL .../quickstart.sh | sudo bash   (or: sudo ./scripts/quickstart.sh)"

# Read before anything else runs, so that an uninstall never installs a
# toolchain on its way to removing what it would have installed.
case "${1:-}" in
  --uninstall) UNINSTALL=1 ;;
  "")          UNINSTALL=0 ;;
  *)           die "Unknown option: $1 (only --uninstall is supported)" ;;
esac
command -v systemctl >/dev/null 2>&1 || die "systemd is required (no systemctl found)."

# ---------------------------------------------------------------------------
# Settings
# ---------------------------------------------------------------------------
INSTALL_MODE="${CASHBACKS_INSTALL:-source}"
case "$INSTALL_MODE" in
  source | release) ;;
  *) die "CASHBACKS_INSTALL must be 'source' or 'release' (got '$INSTALL_MODE')." ;;
esac
CASHBACKS_REPO="${CASHBACKS_REPO:-https://github.com/chinmay28/cashbacks.git}"
CASHBACKS_REF="${CASHBACKS_REF:-main}"
RELEASE_TAG="${CASHBACKS_RELEASE:-latest}"
SVC_USER="${CASHBACKS_USER:-cashbacks}"
PREFIX="${CASHBACKS_PREFIX:-/opt/cashbacks}"
DATA_DIR="${CASHBACKS_DATA_DIR:-/var/lib/cashbacks}"
ENV_FILE="${CASHBACKS_ENV_FILE:-/etc/cashbacks/env}"
PORT="${PORT:-8484}"
HOST="${HOST:-0.0.0.0}"
INSTALL_GO="${INSTALL_GO:-auto}"
BACKUP_KEEP="${BACKUP_KEEP:-10}"

SRC_DIR="$PREFIX/src"
SERVER_BIN="$PREFIX/bin/cashbacksd"
PREV_BIN="$SERVER_BIN.prev"     # kept for rollback
STAGED_BIN="$SERVER_BIN.new"    # built or downloaded, not yet serving
DB_PATH="$DATA_DIR/cashbacks.db"
BACKUP_DIR="$DATA_DIR/upgrade-backups"
SERVICE_NAME="cashbacks"
UNIT_PATH="/etc/systemd/system/${SERVICE_NAME}.service"
# The oldest Go that can start the build; go.mod names the real toolchain,
# which Go fetches by itself.
GO_MIN_MINOR=21
GO_INSTALL_VERSION="1.26.0"

# ---------------------------------------------------------------------------
# Uninstall: undo what an install put on the system, and nothing else.
# ---------------------------------------------------------------------------
# The data directory, the settings file with the token, and the service user
# are kept: losing someone's records should take a command typed on purpose.
if [ "$UNINSTALL" -eq 1 ]; then
  log "Removing Cashbacks (data and settings are kept)"
  systemctl disable --now "${SERVICE_NAME}.service" >/dev/null 2>&1 || true
  rm -f "$UNIT_PATH"
  systemctl daemon-reload || true
  systemctl reset-failed "${SERVICE_NAME}.service" >/dev/null 2>&1 || true
  # Only the two things an install creates under the prefix.
  rm -rf "${PREFIX:?}/src" "${PREFIX:?}/bin"
  rmdir "$PREFIX" 2>/dev/null || true
  ok "service stopped; unit and $PREFIX removed"
  echo
  log "Your data is still at $DATA_DIR and your token at $ENV_FILE."
  log "Delete them with: sudo rm -rf $DATA_DIR $(dirname "$ENV_FILE") && sudo userdel $SVC_USER"
  exit 0
fi

# Run from inside a checkout (sudo ./scripts/quickstart.sh), build that
# checkout as it stands instead of cloning. Release mode never builds.
SELF_DIR="$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")" >/dev/null 2>&1 && pwd)"
LOCAL_CHECKOUT=""
if [ "$INSTALL_MODE" = source ] && top="$(git -C "$SELF_DIR" rev-parse --show-toplevel 2>/dev/null)"; then
  if grep -q '^module github.com/chinmay28/cashbacks$' "$top/go.mod" 2>/dev/null; then
    LOCAL_CHECKOUT="$top"
    SRC_DIR="$top"
  fi
fi

log "Cashbacks quick start"
printf '  %-10s %s\n' "install"  "$INSTALL_MODE$( [ "$INSTALL_MODE" = release ] && echo " ($RELEASE_TAG)" )"
[ "$INSTALL_MODE" = source ] && printf '  %-10s %s\n' "source" "$SRC_DIR"
printf '  %-10s %s\n' "binary"   "$SERVER_BIN"
printf '  %-10s %s\n' "database" "$DB_PATH"
printf '  %-10s %s\n' "settings" "$ENV_FILE"
printf '  %-10s %s\n' "service"  "${SERVICE_NAME}.service (user: $SVC_USER)"
printf '  %-10s %s\n' "listen"   "http://$HOST:$PORT"

# ---------------------------------------------------------------------------
# 1. What the install needs: curl, and for a source build git and Go
# ---------------------------------------------------------------------------
step "[1/7] Prerequisites"

APT=0; command -v apt-get >/dev/null 2>&1 && APT=1
ensure_pkg() {
  command -v "$1" >/dev/null 2>&1 && return 0
  [ "$APT" -eq 1 ] || die "'$1' is missing and there is no apt-get to install it. Install it and re-run."
  log "installing $1…"; apt-get update -y >/dev/null; apt-get install -y "${2:-$1}" >/dev/null
}
ensure_pkg curl
GO_BIN=""
if [ "$INSTALL_MODE" = release ]; then
  ensure_pkg sha256sum coreutils
  ok "curl present; release mode needs no git and no Go"
else
  ensure_pkg git
  GO_BIN="$(command -v go || true)"
  [ -z "$GO_BIN" ] && [ -x /usr/local/go/bin/go ] && GO_BIN=/usr/local/go/bin/go
  go_ok=0
  if [ -n "$GO_BIN" ]; then
    go_minor="$("$GO_BIN" env GOVERSION 2>/dev/null | sed -E 's/^go1\.([0-9]+).*/\1/' || echo 0)"
    [ "${go_minor:-0}" -ge "$GO_MIN_MINOR" ] 2>/dev/null && go_ok=1
  fi
  if [ "$go_ok" -eq 1 ]; then
    ok "git, curl and $("$GO_BIN" version | awk '{print $3}') present"
  else
    [ "$INSTALL_GO" = never ] && die "Install Go >= 1.$GO_MIN_MINOR (https://go.dev/dl) and re-run, or set INSTALL_GO=auto."
    case "$(uname -m)" in
      x86_64)          go_arch=amd64 ;;
      aarch64 | arm64) go_arch=arm64 ;;
      armv6l | armv7l) go_arch=armv6l ;;
      *) die "No automatic Go install for $(uname -m); install Go and re-run." ;;
    esac
    log "installing Go $GO_INSTALL_VERSION ($go_arch) to /usr/local/go…"
    curl -fsSL "https://go.dev/dl/go${GO_INSTALL_VERSION}.linux-${go_arch}.tar.gz" -o /tmp/cashbacks-go.tgz
    rm -rf /usr/local/go
    tar -C /usr/local -xzf /tmp/cashbacks-go.tgz
    rm -f /tmp/cashbacks-go.tgz
    GO_BIN=/usr/local/go/bin/go
    ok "$("$GO_BIN" version | awk '{print $3}') installed"
  fi
fi

# ---------------------------------------------------------------------------
# 2. The service user (home is the data directory, no login shell)
# ---------------------------------------------------------------------------
step "[2/7] Service user '$SVC_USER'"
if id -u "$SVC_USER" >/dev/null 2>&1; then
  ok "user '$SVC_USER' already exists"
else
  nologin="$(command -v nologin || echo /usr/sbin/nologin)"
  useradd --system --home-dir "$DATA_DIR" --no-create-home --shell "$nologin" "$SVC_USER"
  ok "created system user '$SVC_USER'"
fi

# ---------------------------------------------------------------------------
# 3 and 4. The new binary, staged beside the one that is serving
# ---------------------------------------------------------------------------
# Whether this is an upgrade is decided before anything changes.
UPGRADE=0
{ [ -f "$DB_PATH" ] || [ -f "$UNIT_PATH" ]; } && UPGRADE=1
install -d -m 755 "$PREFIX" "$(dirname "$SERVER_BIN")"
NEW_VERSION=""

release_arch() {
  case "$(uname -m)" in
    aarch64 | arm64) echo arm64 ;;
    x86_64 | amd64)  echo amd64 ;;
    *) die "no prebuilt binary for $(uname -m); re-run with CASHBACKS_INSTALL=source to build one." ;;
  esac
}
# owner/repo, from CASHBACKS_REPO, so that a fork's releases are found too.
release_slug() { printf '%s' "$CASHBACKS_REPO" | sed -E 's#^.*github\.com[:/]+##; s#\.git$##; s#/+$##'; }
release_url() {
  if [ "$RELEASE_TAG" = latest ]; then
    printf 'https://github.com/%s/releases/latest/download/%s' "$(release_slug)" "$1"
  else
    printf 'https://github.com/%s/releases/download/%s/%s' "$(release_slug)" "$RELEASE_TAG" "$1"
  fi
}

fetch_release() {
  local arch asset url tmp
  arch="$(release_arch)"
  asset="cashbacksd-linux-$arch"
  url="$(release_url "$asset")"
  tmp="$(mktemp -d)"
  log "downloading $asset ($RELEASE_TAG) from $(release_slug)…"
  curl -fSL --retry 3 --retry-delay 2 -o "$tmp/$asset" "$url" \
    || die "could not download $url. No release '$RELEASE_TAG' for linux/$arch yet? Re-run with CASHBACKS_INSTALL=source."
  # The checksum published beside the binary: absent is a warning, a mismatch is fatal.
  if curl -fsL --retry 2 -o "$tmp/$asset.sha256" "$url.sha256"; then
    (cd "$tmp" && sha256sum -c "$asset.sha256" >/dev/null 2>&1) || die "checksum mismatch on $asset; not installing it."
    ok "sha256 verified"
  else
    warn "no $asset.sha256 published; installing without a checksum."
  fi
  chmod 755 "$tmp/$asset"
  mv "$tmp/$asset" "$STAGED_BIN"
  rm -rf "$tmp"
}

build_source() {
  if [ -n "$LOCAL_CHECKOUT" ]; then
    warn "building your existing checkout as it stands (no git fetch)."
  elif [ -d "$SRC_DIR/.git" ]; then
    log "updating to $CASHBACKS_REF…"
    # The version's patch number is the commit count, so the clone must not be shallow.
    if [ "$(git -C "$SRC_DIR" rev-parse --is-shallow-repository 2>/dev/null)" = true ]; then
      git -C "$SRC_DIR" fetch --unshallow origin || warn "could not deepen the clone; this build will report patch 0."
    fi
    git -C "$SRC_DIR" fetch --filter=blob:none origin "$CASHBACKS_REF" || git -C "$SRC_DIR" fetch origin "$CASHBACKS_REF"
    git -C "$SRC_DIR" checkout -q -B deploy FETCH_HEAD
  else
    log "cloning $CASHBACKS_REPO ($CASHBACKS_REF)…"
    git clone --filter=blob:none --branch "$CASHBACKS_REF" "$CASHBACKS_REPO" "$SRC_DIR" \
      || git clone --branch "$CASHBACKS_REF" "$CASHBACKS_REPO" "$SRC_DIR"
  fi
  [ -f "$SRC_DIR/go.mod" ] || die "no go.mod at $SRC_DIR; did the checkout fail?"
  ok "source at $(git -C "$SRC_DIR" rev-parse --short HEAD 2>/dev/null || echo '?')"

  step "[4/7] Build (one static Go binary, the dashboard embedded)"
  local vflags
  # Root reads a checkout owned by someone else here, which git refuses by default.
  vflags="$(GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=safe.directory GIT_CONFIG_VALUE_0="$SRC_DIR" "$SRC_DIR/scripts/version.sh" --ldflags 2>/dev/null || true)"
  (cd "$SRC_DIR" && CGO_ENABLED=0 GOFLAGS=-buildvcs=false "$GO_BIN" build -trimpath -ldflags "-s -w $vflags" -o "$STAGED_BIN" ./cmd/cashbacksd)
}

if [ "$INSTALL_MODE" = release ]; then
  step "[3/7] Release binary ($RELEASE_TAG)"
  fetch_release
  step "[4/7] Build: skipped (prebuilt binary)"
else
  step "[3/7] Source at $SRC_DIR"
  build_source
fi
# The cheapest test there is, and it catches a binary for the wrong
# architecture before anything is swapped: `version` needs no database.
NEW_VERSION="$("$STAGED_BIN" version 2>/dev/null || true)"
[ -n "$NEW_VERSION" ] || { rm -f "$STAGED_BIN"; die "the new binary does not run on this machine."; }
ok "$NEW_VERSION is staged; the running service is untouched so far"

# ---------------------------------------------------------------------------
# 5. Data directory, settings file, and a backup of a database being upgraded
# ---------------------------------------------------------------------------
step "[5/7] Data, settings and backup"
install -d -o "$SVC_USER" -g "$SVC_USER" -m 700 "$DATA_DIR" "$BACKUP_DIR"
ok "data directory ready ($DATA_DIR, owned by $SVC_USER)"

NEW_TOKEN=""
if [ -f "$ENV_FILE" ]; then
  ok "keeping the settings and token in $ENV_FILE"
else
  install -d -m 700 "$(dirname "$ENV_FILE")"
  NEW_TOKEN="$(head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n')"
  zone="${CASHBACKS_ZONE:-$(timedatectl show -p Timezone --value 2>/dev/null || cat /etc/timezone 2>/dev/null || echo UTC)}"
  ( umask 077; cat > "$ENV_FILE" <<ENV
# Cashbacks settings, read by the systemd unit. Root only: it holds secrets.
# Restart after a change: systemctl restart $SERVICE_NAME

# The API token: what the dashboard, the browser extension and the phone app ask for.
CASHBACKS_TOKEN=$NEW_TOKEN

# Your time zone: deadlines and the digest are reckoned in it.
CASHBACKS_ZONE=$zone

# The dashboard's address as your phone reaches it, for links in notifications.
#CASHBACKS_PUBLIC_URL=http://cashbacks.example.ts.net:$PORT

# Push notifications through ntfy (without it, alerts are only logged).
#CASHBACKS_NTFY_URL=https://ntfy.sh/a-long-secret-topic-name
#CASHBACKS_NTFY_TOKEN=

# A read-only transaction feed from a SimpleFIN bridge.
#CASHBACKS_SIMPLEFIN_URL=
ENV
  )
  ok "made an API token and wrote $ENV_FILE (mode 0600)"
fi

stop_service()  { systemctl stop  "${SERVICE_NAME}.service" 2>/dev/null || true; }
start_service() { systemctl start "${SERVICE_NAME}.service"; }

SNAP=""
if [ "$UPGRADE" -eq 1 ] && [ -f "$DB_PATH" ]; then
  # Stopped first, so that the copy is of a database at rest.
  stop_service
  SNAP="$BACKUP_DIR/cashbacks-$(date +%Y%m%d-%H%M%S).db"
  cp "$DB_PATH" "$SNAP"
  for ext in -wal -shm; do [ -f "${DB_PATH}${ext}" ] && cp "${DB_PATH}${ext}" "${SNAP}${ext}"; done
  chown "$SVC_USER":"$SVC_USER" "$SNAP"* 2>/dev/null || true
  chmod 600 "$SNAP"* 2>/dev/null || true
  ok "database backed up → $SNAP"
  if [ "$BACKUP_KEEP" -gt 0 ]; then
    ls -1t "$BACKUP_DIR"/cashbacks-*.db 2>/dev/null | tail -n +"$((BACKUP_KEEP + 1))" | while read -r old; do
      rm -f "$old" "${old}-wal" "${old}-shm"
    done
  fi
fi

# ---------------------------------------------------------------------------
# 6. Swap the binary in and (re)write the unit
# ---------------------------------------------------------------------------
step "[6/7] systemd service"
HAD_PREV=0
if [ -f "$SERVER_BIN" ]; then cp -f "$SERVER_BIN" "$PREV_BIN"; HAD_PREV=1; fi
chmod 755 "$STAGED_BIN"
# A rename, so it is safe even if the old binary were still running.
mv -f "$STAGED_BIN" "$SERVER_BIN"
ok "installed $SERVER_BIN"

cat > "$UNIT_PATH" <<UNIT
[Unit]
Description=cashbacks: card offers, credits and deals tracker
Documentation=https://github.com/chinmay28/cashbacks
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=$SVC_USER
Group=$SVC_USER
WorkingDirectory=$DATA_DIR
ExecStart=$SERVER_BIN serve
EnvironmentFile=$ENV_FILE
Environment=CASHBACKS_DB=$DB_PATH
Environment=CASHBACKS_BACKUP_DIR=$DATA_DIR/backups
Environment=CASHBACKS_LISTEN=$HOST:$PORT
Restart=on-failure
RestartSec=3

# The data directory is the only path the service can write.
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
PrivateDevices=true
ProtectKernelTunables=true
ProtectControlGroups=true
RestrictAddressFamilies=AF_INET AF_INET6
LockPersonality=true
MemoryDenyWriteExecute=true
ReadWritePaths=$DATA_DIR

[Install]
WantedBy=multi-user.target
UNIT
systemctl daemon-reload
systemctl enable "${SERVICE_NAME}.service" >/dev/null 2>&1 || true
start_service
ok "service enabled and started"

# ---------------------------------------------------------------------------
# 7. Health check, with a rollback for an upgrade that fails it
# ---------------------------------------------------------------------------
step "[7/7] Health check"
# A wildcard address is reached through loopback; a named one as named.
case "$HOST" in 0.0.0.0 | "" | "::" | "[::]") health_host=127.0.0.1 ;; *) health_host="$HOST" ;; esac
health_url="http://$health_host:$PORT/api/v1/health"
check_health() {
  for _ in $(seq 1 30); do
    curl -fsS "$health_url" >/dev/null 2>&1 && return 0
    sleep 0.5
  done
  return 1
}

if check_health; then
  ok "healthy ($health_url): $(curl -fsS "$health_url" 2>/dev/null | sed -n 's/.*"version" *: *"\([^"]*\)".*/\1/p')"
elif [ "$UPGRADE" -eq 1 ] && [ "$HAD_PREV" -eq 1 ]; then
  warn "$NEW_VERSION failed its health check."
  warn "putting back the previous binary and the pre-upgrade database…"
  stop_service
  if [ -n "$SNAP" ] && [ -f "$SNAP" ]; then
    cp "$SNAP" "$DB_PATH"
    for ext in -wal -shm; do
      if [ -f "${SNAP}${ext}" ]; then cp "${SNAP}${ext}" "${DB_PATH}${ext}"; else rm -f "${DB_PATH}${ext}"; fi
    done
    chown "$SVC_USER":"$SVC_USER" "$DB_PATH"* 2>/dev/null || true
  fi
  mv -f "$PREV_BIN" "$SERVER_BIN"
  start_service
  if check_health; then
    die "The upgrade to $NEW_VERSION failed its health check. Rolled back to $("$SERVER_BIN" version 2>/dev/null || echo 'the previous binary') with your data intact. See: journalctl -u ${SERVICE_NAME} -n 80"
  fi
  die "The upgrade and the rollback both failed their health checks. The database copy is safe at $SNAP. See: journalctl -u ${SERVICE_NAME} -n 80"
else
  die "The service is not healthy. See: journalctl -u ${SERVICE_NAME} -n 80 --no-pager"
fi

lan_ip="$(hostname -I 2>/dev/null | awk '{print $1}')"; [ -n "$lan_ip" ] || lan_ip="<this-host>"
verb="installed"; [ "$UPGRADE" -eq 1 ] && verb="upgraded"
if [ "$INSTALL_MODE" = release ]; then
  upgrade_line="re-run with CASHBACKS_INSTALL=release for the next release."
else
  upgrade_line="re-run this script: it builds, backs up, swaps and checks."
fi

cat <<DONE

${C_GREEN}Cashbacks $NEW_VERSION $verb and running.${C_OFF}

  Open it:     http://$lan_ip:$PORT      (http://localhost:$PORT on this machine)
  Database:    $DB_PATH
  Settings:    $ENV_FILE  (token, time zone, ntfy, SimpleFIN)
  Binary:      $SERVER_BIN (static; the dashboard is inside it)
  Upgrade:     $upgrade_line

  Manage the service:
    systemctl status  ${SERVICE_NAME}
    systemctl restart ${SERVICE_NAME}
    journalctl -u ${SERVICE_NAME} -f
DONE
if [ -n "$NEW_TOKEN" ]; then
  cat <<DONE

  ${C_YELLOW}Your API token, shown this once:${C_OFF}

    $NEW_TOKEN

  The dashboard, the browser extension and the phone app ask for it.
  It is kept in $ENV_FILE; read it again with: sudo grep TOKEN $ENV_FILE
DONE
fi
# The extension runs in a browser on a computer, which is rarely this
# machine, and a browser only takes an unpacked extension from its owner's
# hand. So this says where the built one is and what to press.
cat <<DONE

  The browser extension (Chrome, Edge, Brave), on the computer you bank from:
    1. Download and unzip
       https://github.com/$(release_slug)/releases/latest/download/cashbacks-extension.zip
    2. Open chrome://extensions, switch on Developer mode, press
       "Load unpacked" and pick the unzipped cashbacks-extension folder.
    3. On its options page, enter this server's address and the API token.
DONE
cat <<DONE
${C_DIM}
  Keep this on a private network (home LAN, Tailscale, VPN): the token is
  the only thing between the network and your offers. To install the
  dashboard as an app from a browser it must be served over https, for
  example with Tailscale Serve or a reverse proxy; the Android app needs neither.${C_OFF}
DONE
