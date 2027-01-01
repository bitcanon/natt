#!/usr/bin/env bash
# Install or update the NATT SSH server as a systemd service.
# Run as root; re-run to update to the latest GitHub release.
set -euo pipefail

SERVICE_NAME="${SERVICE_NAME:-natt}"
SERVICE_USER="${SERVICE_USER:-natt}"
INSTALL_DIR="${INSTALL_DIR:-/usr/local/bin}"
DATA_DIR="${DATA_DIR:-/var/lib/natt}"
LISTEN="${LISTEN:-}"

usage() {
  cat <<EOF
Usage: sudo $0 [--listen ADDR] [--uninstall]

Downloads the latest NATT release, installs it to ${INSTALL_DIR}, and sets up the systemd service
"${SERVICE_NAME}" running as user "${SERVICE_USER}". If the service already
exists, the binary is replaced and the service is restarted (config is kept).

  --listen ADDR   SSH listen address (default 0.0.0.0:2222; an existing
                  service keeps its address unless this is given)
  --uninstall     Stop and remove the service and binary (data is kept)

Environment: SERVICE_NAME, SERVICE_USER, INSTALL_DIR, DATA_DIR, LISTEN,
  ADMIN_PASSWORD (first install; otherwise prompted, or generated without a TTY)
EOF
}

download_release() {
  local directory="$1" arch releases latest version archive tool
  case "$(uname -m)" in
    x86_64|amd64) arch=amd64 ;;
    i386|i486|i586|i686) arch=386 ;;
    aarch64|arm64) arch=arm64 ;;
    *) echo "unsupported CPU architecture: $(uname -m)" >&2; return 1 ;;
  esac
  for tool in curl tar; do
    if ! command -v "$tool" >/dev/null; then
      echo "$tool is required to download and extract the NATT release" >&2
      return 1
    fi
  done
  releases="https://github.com/bitcanon/natt/releases"
  latest="$(curl --fail --silent --show-error --location \
    --output /dev/null --write-out '%{url_effective}' "${releases}/latest")" || return 1
  version="${latest#"${releases}/tag/v"}"
  if [[ "$latest" == "$version" || ! "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo "cannot determine the latest NATT release from: $latest" >&2
    return 1
  fi
  archive="natt-linux-${arch}-${version}.tgz"
  echo "Downloading NATT ${version} for linux/${arch}..."
  curl --fail --silent --show-error --location \
    --output "${directory}/release.tgz" "${releases}/download/v${version}/${archive}" || return 1
  tar --extract --gzip --file "${directory}/release.tgz" --directory "$directory" \
    --no-same-owner --no-same-permissions natt || return 1
  if [[ ! -s "${directory}/natt" || ! -f "${directory}/natt" || -L "${directory}/natt" ]]; then
    echo "release archive does not contain a regular natt binary" >&2
    return 1
  fi
}

UNINSTALL=0
while [[ $# -gt 0 ]]; do
  case "$1" in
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

UPDATING=0
[[ -f "$UNIT" ]] && UPDATING=1
if [[ -z "$LISTEN" ]]; then
  # Keep the address from an existing unit on update.
  if [[ $UPDATING -eq 1 ]]; then
    LISTEN="$(sed -n 's/.*--listen \([^ ]*\).*/\1/p' "$UNIT" | head -n1)"
  fi
  LISTEN="${LISTEN:-0.0.0.0:2222}"
fi

WORKDIR="$(mktemp -d "${TMPDIR:-/tmp}/natt.XXXXXX")"
trap 'rm -f "$WORKDIR/natt" "$WORKDIR/release.tgz"; rmdir "$WORKDIR"' EXIT
download_release "$WORKDIR"

if ! id "$SERVICE_USER" >/dev/null 2>&1; then
  useradd --system --home-dir "$DATA_DIR" --create-home --shell /usr/sbin/nologin "$SERVICE_USER"
fi
install -d -o "$SERVICE_USER" -m 700 "$DATA_DIR"

install -d "$INSTALL_DIR"
install -m 755 -o root -g root "$WORKDIR/natt" "${BINARY}.new"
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
