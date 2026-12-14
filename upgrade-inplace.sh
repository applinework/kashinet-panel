#!/usr/bin/env bash
set -euo pipefail

# Safe In-Place Upgrade for Heimdall-Panel (100% Preserves x-ui.db, Admins, Clients & Inbounds)
[[ $EUID -ne 0 ]] && { echo "Please run as root (sudo bash upgrade-inplace.sh)"; exit 1; }

BIN_SRC="${1:-./x-ui}"
[[ ! -f "$BIN_SRC" ]] && { echo "Binary not found: $BIN_SRC"; exit 1; }

TS=$(date +%Y%m%d_%H%M%S)
if [[ -f /etc/x-ui/x-ui.db ]]; then
    cp -a /etc/x-ui/x-ui.db "/etc/x-ui/x-ui.db.bak.${TS}"
    echo "[+] Database backed up safely to /etc/x-ui/x-ui.db.bak.${TS}"
fi

systemctl stop x-ui 2>/dev/null || true
if [[ -f /usr/local/x-ui/x-ui ]]; then
    cp -a /usr/local/x-ui/x-ui "/usr/local/x-ui/x-ui.bak.${TS}"
fi

install -m 755 "$BIN_SRC" /usr/local/x-ui/x-ui
systemctl start x-ui
sleep 2
if systemctl is-active --quiet x-ui; then
    echo "[+] Custom Heimdall-Panel upgraded & running! All configs, admins & DB preserved."
else
    echo "[-] Startup failed! Rolling back automatically..."
    [[ -f "/usr/local/x-ui/x-ui.bak.${TS}" ]] && cp -a "/usr/local/x-ui/x-ui.bak.${TS}" /usr/local/x-ui/x-ui
    systemctl start x-ui
    exit 1
fi
