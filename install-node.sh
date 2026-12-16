#!/usr/bin/env bash
set -euo pipefail

# KashiNet Panel — One-Click Headless mTLS Node Installer
# Installs a lightweight Node-Only instance secured exclusively by Master Panel mTLS CA.

[[ $EUID -ne 0 ]] && { echo "[-] Please run as root (sudo bash install-node.sh ...)"; exit 1; }

REPO="${KASHINET_REPO:-applinework/kashinet-panel}"
NODE_PORT="2096"
NODE_PATH=""
CA_B64=""

while [[ $# -gt 0 ]]; do
  case "$1" in
    --port) NODE_PORT="${2:-2096}"; shift 2 ;;
    --path) NODE_PATH="${2:-}"; shift 2 ;;
    --ca-b64) CA_B64="${2:-}"; shift 2 ;;
    --repo) REPO="${2:-$REPO}"; shift 2 ;;
    *) shift ;;
  esac
done

if [[ -z "$CA_B64" ]]; then
  echo "[-] Missing --ca-b64 <BASE64_MASTER_CA>. Generate the command from Panel -> Nodes -> Quick Install Node."
  exit 1
fi

if [[ -z "$NODE_PATH" ]]; then
  RAND_SEG="$(head -c 12 /dev/urandom | base64 | tr -dc 'a-zA-Z0-9' | head -c 12)"
  NODE_PATH="/${RAND_SEG}/"
fi
[[ "$NODE_PATH" != /* ]] && NODE_PATH="/${NODE_PATH}"
[[ "$NODE_PATH" != */ ]] && NODE_PATH="${NODE_PATH}/"

TMP_DIR="$(mktemp -d)"
cleanup() { [[ -d "$TMP_DIR" ]] && rm -rf "$TMP_DIR"; }
trap cleanup EXIT

echo "[*] Installing prerequisites (curl, tar, openssl, python3, unzip)..."
if command -v apt-get >/dev/null 2>&1; then
  DEBIAN_FRONTEND=noninteractive apt-get update -qq >/dev/null 2>&1 || true
  DEBIAN_FRONTEND=noninteractive apt-get install -y -qq curl tar openssl python3 unzip ca-certificates >/dev/null 2>&1
elif command -v dnf >/dev/null 2>&1; then
  dnf install -y -q curl tar openssl python3 unzip ca-certificates >/dev/null 2>&1
elif command -v yum >/dev/null 2>&1; then
  yum install -y -q curl tar openssl python3 unzip ca-certificates >/dev/null 2>&1
fi

CA_PEM="$(printf '%s' "$CA_B64" | base64 -d)"
if ! printf '%s' "$CA_PEM" | openssl x509 -noout >/dev/null 2>&1; then
  echo "[-] Invalid Master CA certificate in --ca-b64."
  exit 1
fi

echo "[*] Downloading KashiNet Node binary from GitHub Releases (${REPO})..."
mkdir -p /usr/local/x-ui/bin /etc/x-ui
curl -fL --retry 3 --connect-timeout 15 \
  "https://github.com/${REPO}/releases/latest/download/heimdall-custom-linux-amd64.tar.gz" \
  -o "${TMP_DIR}/panel.tar.gz"
tar -xzf "${TMP_DIR}/panel.tar.gz" -C "${TMP_DIR}"
install -m 755 "${TMP_DIR}/x-ui" /usr/local/x-ui/x-ui

if [[ ! -x /usr/local/x-ui/bin/xray-linux-amd64 ]]; then
  echo "[*] Installing latest Xray-core (linux-amd64)..."
  XRAY_URL="$(curl -fsSL https://api.github.com/repos/XTLS/Xray-core/releases/latest | python3 -c 'import sys,json; d=json.load(sys.stdin); print(next(a["browser_download_url"] for a in d.get("assets",[]) if a["name"]=="Xray-linux-64.zip"))')"
  curl -fL --retry 3 --connect-timeout 15 "$XRAY_URL" -o "${TMP_DIR}/xray.zip"
  unzip -qo "${TMP_DIR}/xray.zip" -d "${TMP_DIR}/xray"
  install -m 755 "${TMP_DIR}/xray/xray" /usr/local/x-ui/bin/xray-linux-amd64
  [[ -f "${TMP_DIR}/xray/geoip.dat" ]] && cp -f "${TMP_DIR}/xray/geoip.dat" /usr/local/x-ui/bin/geoip.dat
  [[ -f "${TMP_DIR}/xray/geosite.dat" ]] && cp -f "${TMP_DIR}/xray/geosite.dat" /usr/local/x-ui/bin/geosite.dat
fi

SERVER_IP="$(curl -4 -fsS --max-time 6 https://api.ipify.org 2>/dev/null || hostname -I | awk '{print $1}')"
CERT_FILE="/etc/x-ui/node-cert.pem"
KEY_FILE="/etc/x-ui/node-key.pem"

echo "[*] Generating node TLS certificate for ${SERVER_IP}..."
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 \
  -keyout "$KEY_FILE" -out "$CERT_FILE" -days 3650 -nodes \
  -subj "/CN=${SERVER_IP}" \
  -addext "subjectAltName=IP:${SERVER_IP},DNS:localhost" >/dev/null 2>&1
chmod 600 "$KEY_FILE"
chmod 644 "$CERT_FILE"
FINGERPRINT="$(openssl x509 -in "$CERT_FILE" -noout -fingerprint -sha256 | cut -d= -f2 | tr -d ':' | tr '[:upper:]' '[:lower:]')"

cat << 'EOF' > /etc/systemd/system/x-ui.service
[Unit]
Description=KashiNet Node Service (mTLS)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=/usr/local/x-ui
ExecStart=/usr/local/x-ui/x-ui
Restart=on-failure
RestartSec=3
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl stop x-ui 2>/dev/null || true

# Bootstrap x-ui.db if first install
if [[ ! -f /etc/x-ui/x-ui.db ]]; then
  echo "[*] Initializing node database..."
  timeout 4 /usr/local/x-ui/x-ui >/dev/null 2>&1 || true
fi

echo "[*] Configuring Headless mTLS trust CA, port ${NODE_PORT}, and secret base path..."
python3 - "$NODE_PORT" "$NODE_PATH" "$CERT_FILE" "$KEY_FILE" "$CA_PEM" << 'PYEOF'
import sqlite3, sys
port, path, cert, key, ca_pem = sys.argv[1:6]
conn = sqlite3.connect('/etc/x-ui/x-ui.db')
cur = conn.cursor()
cur.execute('CREATE TABLE IF NOT EXISTS settings (id INTEGER PRIMARY KEY AUTOINCREMENT, key TEXT, value TEXT)')
pairs = {
    'webPort': port,
    'webBasePath': path,
    'webCertFile': cert,
    'webKeyFile': key,
    'nodeMtlsClientCAPem': ca_pem.strip(),
}
for k, v in pairs.items():
    cur.execute('SELECT id FROM settings WHERE key = ?', (k,))
    row = cur.fetchone()
    if row:
        cur.execute('UPDATE settings SET value = ? WHERE id = ?', (v, row[0]))
    else:
        cur.execute('INSERT INTO settings (key, value) VALUES (?, ?)', (k, v))
conn.commit()
conn.close()
PYEOF

if command -v ufw >/dev/null 2>&1; then
  ufw allow "${NODE_PORT}/tcp" >/dev/null 2>&1 || true
fi

systemctl enable --now x-ui
sleep 2

if systemctl is-active --quiet x-ui; then
  echo ""
  echo "========================================================================"
  echo "  ✅ KASHINET HEADLESS mTLS NODE IS ONLINE!"
  echo "========================================================================"
  echo "  Scheme           : https"
  echo "  Address          : ${SERVER_IP}"
  echo "  Port             : ${NODE_PORT}"
  echo "  Base Path        : ${NODE_PATH}"
  echo "  TLS Verify Mode  : mTLS (or Pin SHA-256)"
  echo "  Cert SHA-256     : ${FINGERPRINT}"
  echo "========================================================================"
  echo "  Paste these values into Master Panel -> Nodes -> Add Node!"
  echo "========================================================================"
else
  echo "[-] Node failed to start. Check: journalctl -u x-ui -n 30 --no-pager"
  exit 1
fi
