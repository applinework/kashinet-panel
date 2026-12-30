#!/usr/bin/env bash
set -euo pipefail

# Universal Installer & Safe In-Place Upgrader for KashiNet Panel (Kashi Manager)
# - On a fresh server (/usr/local/x-ui missing): runs full KashiNet Panel installer.
# - On an existing server: upgrades binary + x-ui menu in-place (100% preserves x-ui.db, admins, clients & inbounds).
[[ $EUID -ne 0 ]] && { echo "Please run as root (sudo bash upgrade-inplace.sh)"; exit 1; }

REPO="${KASHINET_REPO:-applinework/kashinet-panel}"
RELEASE_URL="https://github.com/${REPO}/releases/download/latest/heimdall-custom-linux-amd64.tar.gz"
CURL_PROXY_ARGS=()
if [[ -n "${XUI_UPDATE_PROXY:-}" ]]; then
    CURL_PROXY_ARGS=(--proxy "$XUI_UPDATE_PROXY")
fi

TMP_DIR=""
write_status() {
    local rc="$1"
    local status_file="${XUI_UPDATE_STATUS_FILE:-}"
    if [[ -n "$status_file" ]]; then
        local state="failed"
        [[ "$rc" -eq 0 ]] && state="success"
        local run_id="${XUI_UPDATE_RUN_ID:-0}"
        local tmp_status="${status_file}.tmp.$$"
        printf '{"runId":"%s","state":"%s","exitCode":%d,"finishedAt":%d}\n' \
            "$run_id" "$state" "$rc" "$(date +%s)" > "$tmp_status" 2>/dev/null || true
        mv -f "$tmp_status" "$status_file" 2>/dev/null || true
    fi
}
cleanup() {
    local rc=$?
    write_status "$rc"
    [[ -n "$TMP_DIR" && -d "$TMP_DIR" ]] && rm -rf "$TMP_DIR"
}
trap cleanup EXIT

MAIN_FOLDER="${XUI_MAIN_FOLDER:-/usr/local/x-ui}"
if [[ ! -d "$MAIN_FOLDER" ]]; then
    echo "[*] Fresh server detected — running full KashiNet Panel installer..."
    bash <(curl -fsSL "${CURL_PROXY_ARGS[@]}" "https://raw.githubusercontent.com/${REPO}/main/install.sh")
    exit $?
fi

BIN_SRC="${1:-}"
if [[ -z "$BIN_SRC" ]]; then
    if [[ -f ./x-ui ]]; then
        BIN_SRC="./x-ui"
    else
        TMP_DIR="$(mktemp -d)"
        echo "[*] Downloading latest KashiNet Panel binary from GitHub Releases (${REPO})..."
        curl -fL --retry 3 --connect-timeout 15 "${CURL_PROXY_ARGS[@]}" -o "${TMP_DIR}/panel.tar.gz" "$RELEASE_URL"
        tar -xzf "${TMP_DIR}/panel.tar.gz" -C "$TMP_DIR"
        BIN_SRC="${TMP_DIR}/x-ui"
    fi
fi

[[ ! -f "$BIN_SRC" ]] && { echo "[-] Binary not found: $BIN_SRC"; exit 1; }
if ! head -c 4 "$BIN_SRC" | grep -q $'\x7fELF'; then
    echo "[-] Downloaded file is not a valid Linux ELF binary. Aborting safely."
    exit 1
fi

TARGET_BIN="${MAIN_FOLDER}/x-ui"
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
curl -fsSL --retry 2 --connect-timeout 10 "${CURL_PROXY_ARGS[@]}" "https://raw.githubusercontent.com/${REPO}/main/x-ui.sh" -o /usr/bin/x-ui && chmod +x /usr/bin/x-ui || true
if ! command -v swanctl >/dev/null 2>&1 && command -v apt-get >/dev/null 2>&1; then
    echo "[*] Installing strongSwan for Surfshark IKEv2 support..."
    DEBIAN_FRONTEND=noninteractive apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq strongswan-swanctl charon-systemd libcharon-extra-plugins libstrongswan-extra-plugins || true
fi
mkdir -p /etc/strongswan.d /etc/swanctl/conf.d /etc/swanctl/x509ca
if [[ -d /etc/systemd/system ]]; then
    mkdir -p /etc/systemd/system/x-ui.service.d
    cat > /etc/systemd/system/x-ui.service.d/20-ikev2.conf <<'EOF'
[Service]
ReadWritePaths=-/etc/strongswan.d -/etc/swanctl
EOF
    systemctl daemon-reload 2>/dev/null || true
fi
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
