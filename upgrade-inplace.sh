#!/usr/bin/env bash
set -euo pipefail

# Safe In-Place Upgrade for KashiNet Panel (100% Preserves x-ui.db, Admins, Clients & Inbounds)
[[ $EUID -ne 0 ]] && { echo "Please run as root (sudo bash upgrade-inplace.sh)"; exit 1; }

REPO="${KASHINET_REPO:-applinework/kashinet-panel}"
RELEASE_URL="https://github.com/${REPO}/releases/download/latest/heimdall-custom-linux-amd64.tar.gz"
TMP_DIR=""
cleanup() { [[ -n "$TMP_DIR" && -d "$TMP_DIR" ]] && rm -rf "$TMP_DIR"; }
trap cleanup EXIT

BIN_SRC="${1:-}"
if [[ -z "$BIN_SRC" ]]; then
    if [[ -f ./x-ui ]]; then
        BIN_SRC="./x-ui"
    else
        TMP_DIR="$(mktemp -d)"
        echo "[*] Downloading latest KashiNet Panel binary from GitHub Releases..."
        curl -fL --retry 3 --connect-timeout 15 -o "${TMP_DIR}/panel.tar.gz" "$RELEASE_URL"
        tar -xzf "${TMP_DIR}/panel.tar.gz" -C "$TMP_DIR"
        BIN_SRC="${TMP_DIR}/x-ui"
    fi
fi

[[ ! -f "$BIN_SRC" ]] && { echo "[-] Binary not found: $BIN_SRC"; exit 1; }
if ! head -c 4 "$BIN_SRC" | grep -q $'\x7fELF'; then
    echo "[-] Downloaded file is not a valid Linux ELF binary. Aborting safely."
    exit 1
fi

TARGET_BIN="/usr/local/x-ui/x-ui"
if [[ ! -d /usr/local/x-ui ]]; then
    echo "[-] /usr/local/x-ui not found. Please install Heimdall-Panel / 3x-ui first."
    exit 1
fi

TS=$(date +%Y%m%d_%H%M%S)
if [[ -f /etc/x-ui/x-ui.db ]]; then
    cp -a /etc/x-ui/x-ui.db "/etc/x-ui/x-ui.db.bak.${TS}"
    echo "[+] Database backed up safely to /etc/x-ui/x-ui.db.bak.${TS}"
fi

systemctl stop x-ui 2>/dev/null || true
if [[ -f "$TARGET_BIN" ]]; then
    cp -a "$TARGET_BIN" "${TARGET_BIN}.bak.${TS}"
fi

install -m 755 "$BIN_SRC" "$TARGET_BIN"
curl -fsSL --retry 2 --connect-timeout 10 "https://raw.githubusercontent.com/${REPO}/main/x-ui.sh" -o /usr/bin/x-ui && chmod +x /usr/bin/x-ui || true
systemctl start x-ui
sleep 2
if systemctl is-active --quiet x-ui; then
    echo "[+] KashiNet Panel upgraded & running! All configs, admins & DB preserved."
else
    echo "[-] Startup failed! Rolling back automatically..."
    [[ -f "${TARGET_BIN}.bak.${TS}" ]] && cp -a "${TARGET_BIN}.bak.${TS}" "$TARGET_BIN"
    systemctl start x-ui
    exit 1
fi
