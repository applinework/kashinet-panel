#!/usr/bin/env bash
set -euo pipefail

# KashiNet 3x-ui v3.12 — Safe In-Place Upgrader (Auto-Backup + Auto-Rollback)
[[ $EUID -ne 0 ]] && { echo "Please run as root (sudo bash upgrade-sanaei-v312.sh)"; exit 1; }

REPO="${KASHINET_REPO:-applinework/kashinet-panel}"
RELEASE_URL="https://github.com/${REPO}/releases/download/sanaei-v3.12/kashinet-sanaei-v312-linux-amd64.tar.gz"
TMP_DIR=""
cleanup() { [[ -n "$TMP_DIR" && -d "$TMP_DIR" ]] && rm -rf "$TMP_DIR"; }
trap cleanup EXIT

TMP_DIR="$(mktemp -d)"
echo "[*] Downloading KashiNet 3x-ui v3.12 binary from GitHub Releases..."
curl -fL --retry 3 --connect-timeout 15 -o "${TMP_DIR}/panel.tar.gz" "$RELEASE_URL"
tar -xzf "${TMP_DIR}/panel.tar.gz" -C "$TMP_DIR"
BIN_SRC="${TMP_DIR}/x-ui"

[[ ! -f "$BIN_SRC" ]] && { echo "[-] Binary not found in archive."; exit 1; }
if ! head -c 4 "$BIN_SRC" | grep -q $'\x7fELF'; then
    echo "[-] Downloaded file is not a valid Linux ELF binary. Aborting safely."
    exit 1
fi

TARGET_BIN="/usr/local/x-ui/x-ui"
[[ ! -d /usr/local/x-ui ]] && { echo "[-] /usr/local/x-ui not found. Please install 3x-ui first."; exit 1; }

TS=$(date +%Y%m%d_%H%M%S)
if [[ -f /etc/x-ui/x-ui.db ]]; then
    cp -a /etc/x-ui/x-ui.db "/etc/x-ui/x-ui.db.bak.${TS}"
    echo "[+] Database backed up safely to /etc/x-ui/x-ui.db.bak.${TS}"
fi

systemctl stop x-ui 2>/dev/null || true
[[ -f "$TARGET_BIN" ]] && cp -a "$TARGET_BIN" "${TARGET_BIN}.bak.${TS}"

install -m 755 "$BIN_SRC" "$TARGET_BIN"
systemctl start x-ui
sleep 2
if systemctl is-active --quiet x-ui; then
    echo "[+] KashiNet 3x-ui v3.12 upgraded & running!"
else
    echo "[-] Startup failed! Rolling back automatically..."
    [[ -f "${TARGET_BIN}.bak.${TS}" ]] && cp -a "${TARGET_BIN}.bak.${TS}" "$TARGET_BIN"
    systemctl start x-ui
    exit 1
fi
