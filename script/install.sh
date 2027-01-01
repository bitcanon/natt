#!/usr/bin/env bash
# Install or update the NATT SSH server as a systemd service.
# Run as root from a checkout of the repository; re-run to update.
set -euo pipefail

PROJDIR="$(cd "$(dirname "$0")/.." && pwd)"
SERVICE_NAME="${SERVICE_NAME:-natt}"
SERVICE_USER="${SERVICE_USER:-natt}"
INSTALL_DIR="${INSTALL_DIR:-/usr/local/bin}"
DATA_DIR="${DATA_DIR:-/var/lib/natt}"
LISTEN="${LISTEN:-}"
PULL=0

usage() {
  cat <<EOF
Usage: sudo $0 [--pull] [--listen ADDR] [--uninstall]

Builds natt, installs it to ${INSTALL_DIR}, and sets up the systemd service
"${SERVICE_NAME}" running as user "${SERVICE_USER}". If the service already
exists, the binary is replaced and the service is restarted (config is kept).

  --pull          git pull --ff-only before building
  --listen ADDR   SSH listen address (default 0.0.0.0:2222; an existing
                  service keeps its address unless this is given)
  --uninstall     Stop and remove the service and binary (data is kept)

Environment: SERVICE_NAME, SERVICE_USER, INSTALL_DIR, DATA_DIR, LISTEN,
  ADMIN_PASSWORD (first install; otherwise prompted, or generated without a TTY)
EOF
}

UNINSTALL=0
while [[ $# -gt 0 ]]; do
  case "$1" in
    --pull) PULL=1 ;;
    --listen) LISTEN="${2:?--listen requires a value}"; shift ;;
    --uninstall) UNINSTALL=1 ;;
    -h|--help) usage; exit 0 ;;
    *) usage >&2; exit 1 ;;
  esac
  shift
done

if [[ "$(uname -s)" != "Linux" ]] || ! command -v systemctl >/dev/null; then
  echo "systemd on Linux is required" >&2
  exit 1
fi
if [[ $EUID -ne 0 ]]; then
  echo "run as root (use sudo)" >&2
  exit 1
fi

UNIT="/etc/systemd/system/${SERVICE_NAME}.service"
BINARY="${INSTALL_DIR}/natt"

if [[ $UNINSTALL -eq 1 ]]; then
  systemctl disable --now "${SERVICE_NAME}.service" 2>/dev/null || true
  rm -f "$UNIT" "$BINARY"
  systemctl daemon-reload
  echo "Removed ${SERVICE_NAME}. Data in ${DATA_DIR} was kept."
  exit 0
fi

# Run go and git as the checkout owner so root does not create root-owned files.
OWNER="$(stat -c %U "$PROJDIR")"
as_owner() {
  if [[ "$OWNER" != root ]]; then
    runuser -u "$OWNER" -- "$@"
  else
    "$@"
  fi
}

if ! as_owner bash -c 'command -v go' >/dev/null; then
  echo "Go is required to build natt (see go.mod for the minimum version)" >&2
  exit 1
fi

cd "$PROJDIR"
if [[ $PULL -eq 1 ]]; then
  as_owner git pull --ff-only
fi

UPDATING=0
[[ -f "$UNIT" ]] && UPDATING=1
if [[ -z "$LISTEN" ]]; then
  # Keep the address from an existing unit on update.
  if [[ $UPDATING -eq 1 ]]; then
    LISTEN="$(sed -n 's/.*--listen \([^ ]*\).*/\1/p' "$UNIT" | head -n1)"
  fi
  LISTEN="${LISTEN:-0.0.0.0:2222}"
fi

echo "Building natt..."
TMPBIN="$(mktemp "${TMPDIR:-/tmp}/natt.XXXXXX")"
trap 'rm -f "$TMPBIN"' EXIT
chmod 755 "$TMPBIN"
chown "$OWNER" "$TMPBIN"
as_owner go build -trimpath -o "$TMPBIN" .

if ! id "$SERVICE_USER" >/dev/null 2>&1; then
  useradd --system --home-dir "$DATA_DIR" --create-home --shell /usr/sbin/nologin "$SERVICE_USER"
fi
install -d -o "$SERVICE_USER" -m 700 "$DATA_DIR"

install -d "$INSTALL_DIR"
install -m 755 -o root -g root "$TMPBIN" "${BINARY}.new"
mv -f "${BINARY}.new" "$BINARY"

# NATT stores its state under $XDG_CONFIG_HOME/natt.
cat >"$UNIT" <<EOF
[Unit]
Description=NATT SSH server
After=network-online.target
Wants=network-online.target

[Service]
User=${SERVICE_USER}
Environment=HOME=${DATA_DIR}
Environment=XDG_CONFIG_HOME=${DATA_DIR}/.config
ExecStart=${BINARY} serve --syslog --listen ${LISTEN}
Restart=on-failure
RestartSec=5
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=${DATA_DIR}

[Install]
WantedBy=multi-user.target
EOF
systemctl daemon-reload

run_as_service_user() {
  runuser -u "$SERVICE_USER" -- env HOME="$DATA_DIR" XDG_CONFIG_HOME="${DATA_DIR}/.config" "$@"
}

if [[ $UPDATING -eq 1 ]]; then
  systemctl restart "${SERVICE_NAME}.service"
  echo "Updated and restarted ${SERVICE_NAME}."
  systemctl --no-pager --lines=5 status "${SERVICE_NAME}.service" || true
  exit 0
fi

echo "Installed ${BINARY} and ${UNIT}."

# The server refuses to start while the initial admin password is unchanged.
GENERATED=0
PASSWORD="${ADMIN_PASSWORD:-}"
if [[ -z "$PASSWORD" ]]; then
  if [[ -t 0 ]]; then
    while :; do
      read -r -s -p "Choose a password for the NATT admin user: " PASSWORD; echo
      read -r -s -p "Confirm password: " CONFIRM; echo
      [[ -n "$PASSWORD" && "$PASSWORD" == "$CONFIRM" ]] && break
      echo "Passwords are empty or do not match; try again." >&2
    done
  else
    PASSWORD="$(head -c 256 /dev/urandom | tr -dc 'A-Za-z0-9' | head -c 24)"
    GENERATED=1
  fi
fi
printf '%s\n' "$PASSWORD" | run_as_service_user "$BINARY" set-password admin
if [[ $GENERATED -eq 1 ]]; then
  echo "Generated admin password: ${PASSWORD}"
fi

systemctl enable "${SERVICE_NAME}.service"
systemctl restart "${SERVICE_NAME}.service"
sleep 2
if systemctl is-active --quiet "${SERVICE_NAME}.service"; then
  echo "${SERVICE_NAME} is running on ${LISTEN}. Log in as admin."
else
  echo "${SERVICE_NAME} did not start; see: journalctl -u ${SERVICE_NAME} -e" >&2
  exit 1
fi
