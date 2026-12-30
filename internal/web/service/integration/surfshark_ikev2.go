package integration

import (
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/util/common"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

const (
	surfsharkIKEv2TagPrefix   = "ss-ikev2-"
	surfsharkIKEv2BalancerTag = "ss-ikev2-auto"
	surfsharkIKEv2YTTagPrefix = "ss-ikev2-yt-"
	surfsharkIKEv2CAPath      = "/etc/swanctl/x509ca/kashinet-surfshark-root.pem"
	surfsharkIKEv2CharonConf  = "/etc/strongswan.d/kashinet-ikev2.conf"
	surfsharkIKEv2ConfDir     = "/etc/swanctl/conf.d"
	surfsharkIKEv2BaseIfID    = 42
	surfsharkIKEv2DefaultMTU  = 1380
	surfsharkIKEv2TableOffset = 100
	surfsharkIKEv2RuleOffset  = 200
)

// Verified Surfshark Root CA (CN=Surfshark Root CA, valid 2018-2028).
const surfsharkDefaultIKEv2RootCA = `-----BEGIN CERTIFICATE-----
MIIFTTCCAzWgAwIBAgIJAMs9S3fqwv+mMA0GCSqGSIb3DQEBCwUAMD0xCzAJBgNV
BAYTAlZHMRIwEAYDVQQKDAlTdXJmc2hhcmsxGjAYBgNVBAMMEVN1cmZzaGFyayBS
b290IENBMB4XDTE4MDMxNDA4NTkyM1oXDTI4MDMxMTA4NTkyM1owPTELMAkGA1UE
BhMCVkcxEjAQBgNVBAoMCVN1cmZzaGFyazEaMBgGA1UEAwwRU3VyZnNoYXJrIFJv
b3QgQ0EwggIiMA0GCSqGSIb3DQEBAQUAA4ICDwAwggIKAoICAQDEGMNj0aisM63o
SkmVJyZPaYX7aPsZtzsxo6m6p5Wta3MGASoryRsBuRaH6VVa0fwbI1nw5ubyxkua
Na4v3zHVwuSq6F1p8S811+1YP1av+jqDcMyojH0ujZSHIcb/i5LtaHNXBQ3qN48C
c7sqBnTIIFpmb5HthQ/4pW+a82b1guM5dZHsh7q+LKQDIGmvtMtO1+NEnmj81BAp
FayiaD1ggvwDI4x7o/Y3ksfWSCHnqXGyqzSFLh8QuQrTmWUm84YHGFxoI1/8AKdI
yVoB6BjcaMKtKs/pbctk6vkzmYf0XmGovDKPQF6MwUekchLjB5gSBNnptSQ9kNgn
TLqi0OpSwI6ixX52Ksva6UM8P01ZIhWZ6ua/T/tArgODy5JZMW+pQ1A6L0b7egIe
ghpwKnPRG+5CzgO0J5UE6gv000mqbmC3CbiS8xi2xuNgruAyY2hUOoV9/BuBev8t
tE5ZCsJH3YlG6NtbZ9hPc61GiBSx8NJnX5QHyCnfic/X87eST/amZsZCAOJ5v4EP
SaKrItt+HrEFWZQIq4fJmHJNNbYvWzCE08AL+5/6Z+lxb/Bm3dapx2zdit3x2e+m
iGHekuiE8lQWD0rXD4+T+nDRi3X+kyt8Ex/8qRiUfrisrSHFzVMRungIMGdO9O/z
CINFrb7wahm4PqU2f12Z9TRCOTXciQIDAQABo1AwTjAdBgNVHQ4EFgQUYRpbQwyD
ahLMN3F2ony3+UqOYOgwHwYDVR0jBBgwFoAUYRpbQwyDahLMN3F2ony3+UqOYOgw
DAYDVR0TBAUwAwEB/zANBgkqhkiG9w0BAQsFAAOCAgEAn9zV7F/XVnFNZhHFrt0Z
S1Yqz+qM9CojLmiyblMFh0p7t+Hh+VKVgMwrz0LwDH4UsOosXA28eJPmech6/bjf
ymkoXISy/NUSTFpUChGO9RabGGxJsT4dugOw9MPaIVZffny4qYOc/rXDXDSfF2b+
303lLPI43y9qoe0oyZ1vtk/UKG75FkWfFUogGNbpOkuz+et5Y0aIEiyg0yh6/l5Q
5h8+yom0HZnREHhqieGbkaGKLkyu7zQ4D4tRK/mBhd8nv+09GtPEG+D5LPbabFVx
KjBMP4Vp24WuSUOqcGSsURHevawPVBfgmsxf1UCjelaIwngdh6WfNCRXa5QQPQTK
ubQvkvXONCDdhmdXQccnRX1nJWhPYi0onffvjsWUfztRypsKzX4dvM9k7xnIcGSG
EnCC4RCgt1UiZIj7frcCMssbA6vJ9naM0s7JF7N3VKeHJtqe1OCRHMYnWUZt9vrq
X6IoIHlZCoLlv39wFW9QNxelcAOCVbD+19MZ0ZXt7LitjIqe7yF5WxDQN4xru087
FzQ4Hfj7eH1SNLLyKZkA1eecjmRoi/OoqAt7afSnwtQLtMUc2bQDg6rHt5C0e4dC
LqP/9PGZTSJiwmtRHJ/N5qYWIh9ju83APvLm/AGBTR2pXmj9G3KdVOkpIC7L35dI
623cSEC3Q3UZutsEm/UplsM=
-----END CERTIFICATE-----`

var (
	surfsharkIKEv2Mu           sync.Mutex
	surfsharkIKEv2VIPRe        = regexp.MustCompile(`10\.\d{1,3}\.\d{1,3}\.\d{1,3}`)
	surfsharkIKEv2InstallVIPRe = regexp.MustCompile(`installing new virtual IP (10\.\d{1,3}\.\d{1,3}\.\d{1,3})`)
	surfsharkIKEv2IDRe         = regexp.MustCompile(`[^a-z0-9-]+`)
)

// SurfsharkIKEv2Tunnel represents one isolated strongSwan + xfrmN tunnel bound to an Xray freedom outbound.
type SurfsharkIKEv2Tunnel struct {
	ID              string `json:"id"`
	OutboundTag     string `json:"outboundTag"`
	ConnectionName  string `json:"connectionName"`
	CountryCode     string `json:"countryCode,omitempty"`
	Location        string `json:"location,omitempty"`
	IfID            int    `json:"ifId"`
	InterfaceName   string `json:"interfaceName"`
	TableID         int    `json:"tableId"`
	RulePriority    int    `json:"rulePriority"`
	VirtualIP        string   `json:"virtualIp,omitempty"`
	ExitIP           string   `json:"exitIp,omitempty"`
	Status           string   `json:"status"` // connected | pending | error | configured
	LastError        string   `json:"lastError,omitempty"`
	LastPingMs       int64    `json:"lastPingMs,omitempty"`
	LastJitterMs     int64    `json:"lastJitterMs,omitempty"`
	LastIranPingMs   int64    `json:"lastIranPingMs,omitempty"`
	LastPhonePingMs  int64    `json:"lastPhonePingMs,omitempty"`
	LastPacket64kOK  *bool    `json:"lastPacket64kOk,omitempty"`
	LastDownloadMbps float64  `json:"lastDownloadMbps,omitempty"`
	TargetInboundID  []int    `json:"targetInboundIds,omitempty"`
	InboundTags      []string `json:"inboundTags,omitempty"`
	UpdatedAt        int64    `json:"updatedAt"`
}

// SurfsharkIKEv2BalancerConfig stores the zero-disconnect IKEv2 smart balancer state.
type SurfsharkIKEv2BalancerConfig struct {
	Enabled              bool     `json:"enabled"`
	TargetInboundIDs     []int    `json:"targetInboundIds,omitempty"`
	InboundTags          []string `json:"inboundTags,omitempty"`
	OutboundTags         []string `json:"outboundTags,omitempty"`
	AutoSpeedIntervalMin int      `json:"autoSpeedIntervalMin,omitempty"`
	ActiveFastestTag     string   `json:"activeFastestTag,omitempty"`
	LastSpeedCheckAt     int64    `json:"lastSpeedCheckAt,omitempty"`
	UpdatedAt            int64    `json:"updatedAt,omitempty"`
}

// SurfsharkIKEv2BalancerRequest enables/disables the zero-disconnect IKEv2 smart balancer.
type SurfsharkIKEv2BalancerRequest struct {
	Enabled              bool     `json:"enabled"`
	TargetInboundIDs     []int    `json:"targetInboundIds"`
	OutboundTags         []string `json:"outboundTags"`
	AutoSpeedIntervalMin int      `json:"autoSpeedIntervalMin"`
}

// SurfsharkIKEv2YouTubeConfig stores Ad-Free YouTube IKEv2 state.
type SurfsharkIKEv2YouTubeConfig struct {
	Enabled          bool     `json:"enabled"`
	Mode             string   `json:"mode"` // inbound | split
	TargetInboundIDs []int    `json:"targetInboundIds,omitempty"`
	InboundTags      []string `json:"inboundTags,omitempty"`
	OutboundTag      string   `json:"outboundTag,omitempty"`
	ConnectionName   string   `json:"connectionName,omitempty"`
	Location         string   `json:"location,omitempty"`
	ExitIP           string   `json:"exitIp,omitempty"`
	PingMs           int64    `json:"pingMs,omitempty"`
	DownloadMbps     float64  `json:"downloadMbps,omitempty"`
	UpdatedAt        int64    `json:"updatedAt,omitempty"`
}

// SurfsharkIKEv2YouTubeRequest configures Ad-Free YouTube over IKEv2.
type SurfsharkIKEv2YouTubeRequest struct {
	Enabled          bool   `json:"enabled"`
	Mode             string `json:"mode"` // inbound | split
	TargetInboundIDs []int  `json:"targetInboundIds"`
	ConnectionName   string `json:"connectionName"`
}

// SurfsharkIKEv2Config stores Manual Setup IKEv2 credentials, optional custom Root CA, active tunnels, balancer, and YT config.
type SurfsharkIKEv2Config struct {
	Username      string                       `json:"username"`
	Password      string                       `json:"password"`
	CustomCACert  string                       `json:"customCaCert,omitempty"`
	HasCustomCA   bool                         `json:"hasCustomCa"`
	Tunnels       []SurfsharkIKEv2Tunnel       `json:"tunnels,omitempty"`
	Balancer      SurfsharkIKEv2BalancerConfig `json:"balancer,omitempty"`
	YouTubeAdFree SurfsharkIKEv2YouTubeConfig  `json:"youtubeAdFree,omitempty"`
	UpdatedAt     int64                        `json:"updatedAt,omitempty"`
}

// SurfsharkIKEv2ConfigRequest updates IKEv2 credentials and optional custom Root CA PEM.
type SurfsharkIKEv2ConfigRequest struct {
	Username     string `json:"username"`
	Password     string `json:"password"`
	CustomCACert string `json:"customCaCert"`
	ResetCA      bool   `json:"resetCa"`
}

// SurfsharkIKEv2AddRequest creates a standalone IKEv2 freedom outbound with optional inbound routing.
type SurfsharkIKEv2AddRequest struct {
	ConnectionName   string `json:"connectionName"`
	CountryCode      string `json:"countryCode"`
	Location         string `json:"location"`
	OutboundTag      string `json:"outboundTag,omitempty"`
	TargetInboundIDs []int  `json:"targetInboundIds,omitempty"`
}

// SurfsharkIKEv2ProbeRequest probes a single Surfshark location on a temporary xfrm99 interface without changing Xray.
type SurfsharkIKEv2ProbeRequest struct {
	ConnectionName string `json:"connectionName"`
	CountryCode    string `json:"countryCode"`
	Location       string `json:"location"`
	IranRelayAddr  string `json:"iranRelayAddr"`
}

// SurfsharkIKEv2TestResult reports live tunnel state, real-packet RTT/jitter/64KB MTU, optional Iran relay RTT, and throughput.
type SurfsharkIKEv2TestResult struct {
	OutboundTag    string  `json:"outboundTag"`
	ConnectionName string  `json:"connectionName,omitempty"`
	CountryCode    string  `json:"countryCode,omitempty"`
	Location       string  `json:"location,omitempty"`
	Connected      bool    `json:"connected"`
	VirtualIP      string  `json:"virtualIp,omitempty"`
	ExitIP         string  `json:"exitIp,omitempty"`
	IranPingMs     int64   `json:"iranPingMs,omitempty"`
	EstPhonePingMs int64   `json:"estPhonePingMs,omitempty"`
	LatencyMs      int64   `json:"latencyMs,omitempty"`
	JitterMs       int64   `json:"jitterMs,omitempty"`
	Packet64kOK    bool    `json:"packet64kOk"`
	DownloadMbps   float64 `json:"downloadMbps,omitempty"`
	Message        string  `json:"message,omitempty"`
}

// ValidateIKEv2CACert checks that pemData contains at least one valid X.509 certificate.
func ValidateIKEv2CACert(pemData string) error {
	trimmed := strings.TrimSpace(pemData)
	if trimmed == "" {
		return common.NewError("empty CA certificate")
	}
	block, _ := pem.Decode([]byte(trimmed))
	if block == nil {
		return common.NewError("invalid PEM certificate format")
	}
	if _, err := x509.ParseCertificate(block.Bytes); err != nil {
		return fmt.Errorf("invalid X.509 certificate: %w", err)
	}
	return nil
}

// EffectiveIKEv2CACert returns the custom Root CA if set and valid, otherwise the embedded Surfshark Root CA.
func EffectiveIKEv2CACert(cfg SurfsharkIKEv2Config) (string, error) {
	if custom := strings.TrimSpace(cfg.CustomCACert); custom != "" {
		if err := ValidateIKEv2CACert(custom); err != nil {
			return "", err
		}
		return custom + "\n", nil
	}
	if err := ValidateIKEv2CACert(surfsharkDefaultIKEv2RootCA); err != nil {
		return "", err
	}
	return strings.TrimSpace(surfsharkDefaultIKEv2RootCA) + "\n", nil
}

// NextAvailableIKEv2IfID picks the lowest unused xfrm interface ID starting from 42.
func NextAvailableIKEv2IfID(tunnels []SurfsharkIKEv2Tunnel) int {
	used := make(map[int]bool, len(tunnels))
	for _, t := range tunnels {
		if t.IfID > 0 {
			used[t.IfID] = true
		}
	}
	for id := surfsharkIKEv2BaseIfID; id < surfsharkIKEv2BaseIfID+500; id++ {
		if id == 99 {
			continue // reserved for temporary sequential location probe (xfrm99)
		}
		if !used[id] {
			return id
		}
	}
	return surfsharkIKEv2BaseIfID
}

func sanitizeIKEv2Slug(connectionName string) string {
	base := strings.ToLower(strings.TrimSpace(connectionName))
	base = strings.TrimSuffix(base, ".prod.surfshark.com")
	base = surfsharkIKEv2IDRe.ReplaceAllString(base, "-")
	base = strings.Trim(base, "-")
	if base == "" {
		base = "de-fra"
	}
	return base
}

// BuildIKEv2FreedomOutbound builds a standalone Xray freedom outbound bound to an xfrm interface.
func BuildIKEv2FreedomOutbound(t SurfsharkIKEv2Tunnel) map[string]any {
	return map[string]any{
		"tag":      t.OutboundTag,
		"protocol": "freedom",
		"settings": map[string]any{
			"domainStrategy": "UseIPv4",
		},
		"streamSettings": map[string]any{
			"sockopt": map[string]any{
				"interface": t.InterfaceName,
			},
		},
	}
}

// RenderSurfsharkIKEv2SwanctlConf renders an isolated swanctl config for one Surfshark IKEv2 location.
func RenderSurfsharkIKEv2SwanctlConf(t SurfsharkIKEv2Tunnel, username, password, localAddr string) string {
	escapedPass := strings.ReplaceAll(password, `\`, `\\`)
	escapedPass = strings.ReplaceAll(escapedPass, `"`, `\"`)
	localLine := ""
	if la := strings.TrimSpace(localAddr); la != "" {
		localLine = fmt.Sprintf("    local_addrs = %s\n", la)
	}
	return fmt.Sprintf(`connections {
  kashinet-%s {
    version = 2
%s    remote_addrs = %s
    vips = 0.0.0.0
    mobike = no
    if_id_in = %d
    if_id_out = %d
    dpd_delay = 30s
    dpd_timeout = 90s
    proposals = chacha20poly1305-prfsha256-ecp521,aes256gcm16-prfsha256-ecp521,aes256-sha256-modp2048,default
    local {
      auth = eap-mschapv2
      eap_id = %s
    }
    remote {
      auth = pubkey
      id = %s
    }
    children {
      net {
        remote_ts = 0.0.0.0/0
        esp_proposals = aes256gcm16-ecp521,chacha20poly1305-ecp521,aes256gcm16,aes256-sha256,default
        dpd_action = restart
        close_action = restart
        start_action = none
      }
    }
  }
}
secrets {
  eap-kashinet-%s {
    id = %s
    secret = "%s"
  }
}
`, t.ID, localLine, t.ConnectionName, t.IfID, t.IfID, username, t.ConnectionName, t.ID, username, escapedPass)
}

func (s *SurfsharkService) saveCredentialsRaw(creds *SurfsharkCredentials) error {
	creds.KeyAudit = nil
	creds.IKEv2.HasCustomCA = strings.TrimSpace(creds.IKEv2.CustomCACert) != ""
	raw, err := json.Marshal(creds)
	if err != nil {
		return err
	}
	return s.SetSurfshark(string(raw))
}

func writeIKEv2CAIfPresent(caPEM string) error {
	if runtime.GOOS != "linux" {
		return nil
	}
	dir := filepath.Dir(surfsharkIKEv2CAPath)
	if _, err := os.Stat(dir); err != nil {
		return nil
	}
	return os.WriteFile(surfsharkIKEv2CAPath, []byte(caPEM), 0o644)
}

func ensureStrongSwanInstalled() error {
	if runtime.GOOS != "linux" {
		return nil
	}
	if _, err := exec.LookPath("swanctl"); err == nil {
		return nil
	}
	return common.NewError("strongSwan (swanctl) is not installed; run: apt-get update && apt-get install -y strongswan-swanctl charon-systemd libcharon-extra-plugins libstrongswan-extra-plugins && systemctl restart x-ui")
}

func ensureStrongSwanIsolatedConfig() error {
	if runtime.GOOS != "linux" {
		return nil
	}
	_ = os.MkdirAll(filepath.Dir(surfsharkIKEv2CharonConf), 0o755)
	_ = os.MkdirAll(filepath.Dir(surfsharkIKEv2CAPath), 0o755)
	_ = os.MkdirAll(surfsharkIKEv2ConfDir, 0o755)
	content := "charon {\n  install_routes = no\n  plugins {\n    resolve {\n      load = no\n    }\n  }\n}\n"
	return os.WriteFile(surfsharkIKEv2CharonConf, []byte(content), 0o644)
}

func detectLinuxWANInterface() string {
	out, err := exec.Command("sh", "-c", "ip route show default | awk '/default/ {print $5; exit}'").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func detectLinuxWANIP(wanDev string) string {
	if wanDev != "" {
		out, err := exec.Command("sh", "-c", fmt.Sprintf("ip -4 -o addr show dev %s scope global | awk '{split($4,a,\"/\"); if (a[1] !~ /^10\\./) {print a[1]; exit}}'", wanDev)).Output()
		if err == nil {
			if ip := strings.TrimSpace(string(out)); ip != "" {
				return ip
			}
		}
	}
	return ""
}

func bringUpIKEv2Linux(t *SurfsharkIKEv2Tunnel, cfg SurfsharkIKEv2Config) error {
	if runtime.GOOS != "linux" {
		t.Status = "configured"
		t.LastError = "OS-level xfrm tunnels require Linux; Xray outbound was saved"
		return nil
	}
	if err := ensureStrongSwanInstalled(); err != nil {
		return err
	}
	if err := ensureStrongSwanIsolatedConfig(); err != nil {
		return err
	}
	caPEM, err := EffectiveIKEv2CACert(cfg)
	if err != nil {
		return err
	}
	if err := os.WriteFile(surfsharkIKEv2CAPath, []byte(caPEM), 0o644); err != nil {
		return err
	}
	wanDev := detectLinuxWANInterface()
	if wanDev == "" {
		return common.NewError("could not detect default WAN interface")
	}

	// Create or reset isolated xfrm interface.
	_ = exec.Command("ip", "link", "del", t.InterfaceName).Run()
	if out, err := exec.Command("ip", "link", "add", t.InterfaceName, "type", "xfrm", "dev", wanDev, "if_id", strconv.Itoa(t.IfID)).CombinedOutput(); err != nil {
		return fmt.Errorf("failed to create %s: %w (%s)", t.InterfaceName, err, strings.TrimSpace(string(out)))
	}
	_ = exec.Command("ip", "link", "set", "dev", t.InterfaceName, "mtu", strconv.Itoa(surfsharkIKEv2DefaultMTU)).Run()
	_ = exec.Command("ip", "link", "set", t.InterfaceName, "up").Run()
	_ = exec.Command("sysctl", "-w", "net.ipv4.conf.all.rp_filter=0", "net.ipv4.conf."+t.InterfaceName+".rp_filter=0").Run()

	confPath := filepath.Join(surfsharkIKEv2ConfDir, "kashinet-"+t.ID+".conf")
	wanIP := detectLinuxWANIP(wanDev)
	confContent := RenderSurfsharkIKEv2SwanctlConf(*t, cfg.Username, cfg.Password, wanIP)
	if err := os.WriteFile(confPath, []byte(confContent), 0o600); err != nil {
		return err
	}

	if err := exec.Command("systemctl", "is-active", "--quiet", "strongswan").Run(); err != nil {
		_ = exec.Command("systemctl", "restart", "strongswan").Run()
		time.Sleep(2 * time.Second)
	}
	_ = exec.Command("swanctl", "--load-all").Run()
	initOut, err := exec.Command("swanctl", "--initiate", "--child", "net", "--ike", "kashinet-"+t.ID).CombinedOutput()
	if err != nil {
		return fmt.Errorf("ikev2 initiate failed: %w (%s)", err, strings.TrimSpace(string(initOut)))
	}

	vip := ""
	if m := surfsharkIKEv2InstallVIPRe.FindStringSubmatch(string(initOut)); len(m) == 2 {
		vip = m[1]
	}
	if vip == "" {
		sasOut, _ := exec.Command("swanctl", "--list-sas", "--ike", "kashinet-"+t.ID).Output()
		vip = surfsharkIKEv2VIPRe.FindString(string(sasOut))
	}
	if vip == "" {
		vip = surfsharkIKEv2VIPRe.FindString(string(initOut))
	}
	if vip == "" {
		return common.NewError("ikev2 connected but no virtual IP was assigned")
	}
	t.VirtualIP = vip

	// Ensure VIP lives solely on xfrmN and routes via dedicated policy table.
	_ = exec.Command("ip", "addr", "del", vip+"/32", "dev", wanDev).Run()
	_ = exec.Command("ip", "addr", "del", vip+"/32", "dev", "lo").Run()
	_ = exec.Command("ip", "route", "flush", "table", "220").Run()
	for i := 0; i < 5; i++ {
		if err := exec.Command("ip", "rule", "del", "table", strconv.Itoa(t.TableID)).Run(); err != nil {
			break
		}
	}
	_ = exec.Command("ip", "addr", "replace", vip+"/32", "dev", t.InterfaceName).Run()
	_ = exec.Command("ip", "route", "replace", "default", "dev", t.InterfaceName, "table", strconv.Itoa(t.TableID)).Run()
	if out, err := exec.Command("ip", "rule", "add", "from", vip, "table", strconv.Itoa(t.TableID), "priority", strconv.Itoa(t.RulePriority)).CombinedOutput(); err != nil {
		return fmt.Errorf("failed to add policy rule: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	_ = exec.Command("ip", "rule", "del", "oif", t.InterfaceName, "table", strconv.Itoa(t.TableID)).Run()
	_ = exec.Command("ip", "rule", "add", "oif", t.InterfaceName, "table", strconv.Itoa(t.TableID), "priority", strconv.Itoa(t.RulePriority+1)).Run()
	time.Sleep(500 * time.Millisecond)

	if ipOut, err := exec.Command("curl", "-4", "--interface", t.InterfaceName, "-s", "--max-time", "8", "https://api.ipify.org").Output(); err == nil {
		t.ExitIP = strings.TrimSpace(string(ipOut))
	}
	t.Status = "connected"
	t.LastError = ""
	return nil
}

func tearDownIKEv2Linux(t SurfsharkIKEv2Tunnel) {
	if runtime.GOOS != "linux" {
		return
	}
	_ = exec.Command("swanctl", "--terminate", "--ike", "kashinet-"+t.ID).Run()
	if t.TableID > 0 {
		for i := 0; i < 5; i++ {
			if err := exec.Command("ip", "rule", "del", "table", strconv.Itoa(t.TableID)).Run(); err != nil {
				break
			}
		}
		_ = exec.Command("ip", "route", "flush", "table", strconv.Itoa(t.TableID)).Run()
	}
	if t.InterfaceName != "" {
		_ = exec.Command("ip", "link", "del", t.InterfaceName).Run()
	}
	if t.ID != "" {
		_ = os.Remove(filepath.Join(surfsharkIKEv2ConfDir, "kashinet-"+t.ID+".conf"))
	}
	_ = exec.Command("swanctl", "--load-all").Run()
}

func resolveInboundTagsByIDs(ids []int) []string {
	if len(ids) == 0 {
		return nil
	}
	db := database.GetDB()
	if db == nil {
		return nil
	}
	var inbounds []model.Inbound
	if err := db.Where("id IN ?", ids).Find(&inbounds).Error; err != nil {
		return nil
	}
	seen := make(map[string]bool)
	var tags []string
	for _, ib := range inbounds {
		if ib.Tag != "" && !seen[ib.Tag] {
			seen[ib.Tag] = true
			tags = append(tags, ib.Tag)
		}
	}
	return tags
}

// SaveIKEv2Config saves Surfshark IKEv2 credentials and optional custom Root CA certificate.
func (s *SurfsharkService) SaveIKEv2Config(req SurfsharkIKEv2ConfigRequest) (*SurfsharkIKEv2Config, error) {
	creds, err := s.GetData()
	if err != nil {
		return nil, err
	}
	user := strings.TrimSpace(req.Username)
	pass := strings.TrimSpace(req.Password)
	if user != "" {
		creds.IKEv2.Username = user
	}
	if pass != "" {
		creds.IKEv2.Password = pass
	}
	if req.ResetCA {
		creds.IKEv2.CustomCACert = ""
	} else if trimmedCA := strings.TrimSpace(req.CustomCACert); trimmedCA != "" {
		if err := ValidateIKEv2CACert(trimmedCA); err != nil {
			return nil, err
		}
		creds.IKEv2.CustomCACert = trimmedCA
	}
	creds.IKEv2.HasCustomCA = strings.TrimSpace(creds.IKEv2.CustomCACert) != ""
	creds.IKEv2.UpdatedAt = time.Now().Unix()

	caPEM, err := EffectiveIKEv2CACert(creds.IKEv2)
	if err != nil {
		return nil, err
	}
	_ = writeIKEv2CAIfPresent(caPEM)

	if err := s.saveCredentialsRaw(creds); err != nil {
		return nil, err
	}
	return &creds.IKEv2, nil
}

// AddIKEv2Tunnel creates an isolated strongSwan xfrmN tunnel and registers it as a standalone Xray freedom outbound.
func (s *SurfsharkService) AddIKEv2Tunnel(req SurfsharkIKEv2AddRequest) (*SurfsharkIKEv2Tunnel, error) {
	surfsharkIKEv2Mu.Lock()
	defer surfsharkIKEv2Mu.Unlock()
	creds, err := s.GetData()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(creds.IKEv2.Username) == "" || strings.TrimSpace(creds.IKEv2.Password) == "" {
		return nil, common.NewError("please save Surfshark IKEv2 username and password first")
	}
	connName := strings.TrimSpace(req.ConnectionName)
	if connName == "" {
		return nil, common.NewError("please select a Surfshark location")
	}
	slug := sanitizeIKEv2Slug(connName)
	tag := strings.TrimSpace(req.OutboundTag)
	if tag == "" {
		tag = surfsharkIKEv2TagPrefix + slug
	}

	// Reuse existing tunnel slot if re-creating the same outboundTag.
	var tunnel SurfsharkIKEv2Tunnel
	existingIdx := -1
	for i, t := range creds.IKEv2.Tunnels {
		if t.OutboundTag == tag {
			existingIdx = i
			tunnel = t
			break
		}
	}
	if existingIdx < 0 {
		ifID := NextAvailableIKEv2IfID(creds.IKEv2.Tunnels)
		tunnel = SurfsharkIKEv2Tunnel{
			ID:            slug,
			OutboundTag:   tag,
			IfID:          ifID,
			InterfaceName: fmt.Sprintf("xfrm%d", ifID),
			TableID:       surfsharkIKEv2TableOffset + ifID,
			RulePriority:  surfsharkIKEv2RuleOffset + ifID,
		}
	}
	tunnel.ConnectionName = connName
	tunnel.CountryCode = strings.ToUpper(strings.TrimSpace(req.CountryCode))
	tunnel.Location = strings.TrimSpace(req.Location)
	tunnel.TargetInboundID = req.TargetInboundIDs
	tunnel.InboundTags = resolveInboundTagsByIDs(req.TargetInboundIDs)
	tunnel.UpdatedAt = time.Now().Unix()

	if err := bringUpIKEv2Linux(&tunnel, creds.IKEv2); err != nil {
		tunnel.Status = "error"
		tunnel.LastError = err.Error()
		if existingIdx >= 0 {
			creds.IKEv2.Tunnels[existingIdx] = tunnel
		} else {
			creds.IKEv2.Tunnels = append(creds.IKEv2.Tunnels, tunnel)
		}
		_ = s.saveCredentialsRaw(creds)
		return &tunnel, err
	}

	// Update Xray template with standalone freedom outbound (NO balancer).
	tpl, err := s.GetXrayConfigTemplate()
	if err != nil {
		return nil, err
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(tpl), &cfg); err != nil {
		return nil, err
	}
	rawObs, _ := cfg["outbounds"].([]any)
	nextObs := make([]any, 0, len(rawObs)+1)
	for _, o := range rawObs {
		m, ok := o.(map[string]any)
		if ok && m["tag"] == tunnel.OutboundTag {
			continue
		}
		nextObs = append(nextObs, o)
	}
	nextObs = append(nextObs, BuildIKEv2FreedomOutbound(tunnel))
	cfg["outbounds"] = nextObs

	// Optionally add direct inbound -> outbound routing rule.
	routing, _ := cfg["routing"].(map[string]any)
	if routing == nil {
		routing = map[string]any{"domainStrategy": "AsIs", "rules": []any{}}
		cfg["routing"] = routing
	}
	rawRules, _ := routing["rules"].([]any)
	cleanedRules := make([]any, 0, len(rawRules)+1)
	for _, r := range rawRules {
		m, ok := r.(map[string]any)
		if ok {
			if ot, _ := m["outboundTag"].(string); ot == tunnel.OutboundTag {
				continue
			}
		}
		cleanedRules = append(cleanedRules, r)
	}
	if len(tunnel.InboundTags) > 0 {
		newRule := map[string]any{
			"type":        "field",
			"inboundTag":  tunnel.InboundTags,
			"outboundTag": tunnel.OutboundTag,
		}
		cleanedRules = append([]any{newRule}, cleanedRules...)
	}
	routing["rules"] = cleanedRules

	updatedTpl, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := s.SaveXrayConfigTemplate(string(updatedTpl)); err != nil {
		return nil, err
	}

	if existingIdx >= 0 {
		creds.IKEv2.Tunnels[existingIdx] = tunnel
	} else {
		creds.IKEv2.Tunnels = append(creds.IKEv2.Tunnels, tunnel)
	}
	if err := s.saveCredentialsRaw(creds); err != nil {
		return nil, err
	}

	xraySvc := &service.XrayService{}
	if err := xraySvc.RestartXray(false); err != nil {
		xraySvc.SetToNeedRestart()
	}
	return &tunnel, nil
}

// DeleteIKEv2Tunnel tears down the OS xfrm tunnel and removes the Xray outbound & its direct routing rule.
func (s *SurfsharkService) DeleteIKEv2Tunnel(outboundTag string) (*SurfsharkIKEv2Config, error) {
	surfsharkIKEv2Mu.Lock()
	defer surfsharkIKEv2Mu.Unlock()
	tag := strings.TrimSpace(outboundTag)
	if tag == "" {
		return nil, common.NewError("outboundTag is required")
	}
	creds, err := s.GetData()
	if err != nil {
		return nil, err
	}
	var remaining []SurfsharkIKEv2Tunnel
	for _, t := range creds.IKEv2.Tunnels {
		if t.OutboundTag == tag {
			tearDownIKEv2Linux(t)
			continue
		}
		remaining = append(remaining, t)
	}
	creds.IKEv2.Tunnels = remaining
	creds.IKEv2.UpdatedAt = time.Now().Unix()

	if tpl, tErr := s.GetXrayConfigTemplate(); tErr == nil {
		var cfg map[string]any
		if json.Unmarshal([]byte(tpl), &cfg) == nil {
			if rawObs, ok := cfg["outbounds"].([]any); ok {
				nextObs := make([]any, 0, len(rawObs))
				for _, o := range rawObs {
					if m, ok := o.(map[string]any); ok && m["tag"] == tag {
						continue
					}
					nextObs = append(nextObs, o)
				}
				cfg["outbounds"] = nextObs
			}
			if routing, ok := cfg["routing"].(map[string]any); ok {
				if rawRules, ok := routing["rules"].([]any); ok {
					nextRules := make([]any, 0, len(rawRules))
					for _, r := range rawRules {
						if m, ok := r.(map[string]any); ok {
							if ot, _ := m["outboundTag"].(string); ot == tag {
								continue
							}
						}
						nextRules = append(nextRules, r)
					}
					routing["rules"] = nextRules
				}
			}
			if updatedTpl, mErr := json.MarshalIndent(cfg, "", "  "); mErr == nil {
				_ = s.SaveXrayConfigTemplate(string(updatedTpl))
			}
		}
	}

	if err := s.saveCredentialsRaw(creds); err != nil {
		return nil, err
	}
	xraySvc := &service.XrayService{}
	if err := xraySvc.RestartXray(false); err != nil {
		xraySvc.SetToNeedRestart()
	}
	return &creds.IKEv2, nil
}

var surfsharkIKEv2PingAvgRe = regexp.MustCompile(`(?:rtt|round-trip) min/avg/max(?:/mdev)? = [0-9.]+/([0-9.]+)/`)

func measureIranRelayPingMs(rawAddr string) int64 {
	addr := strings.TrimSpace(rawAddr)
	if addr == "" {
		return 0
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		host = strings.Trim(addr, "[]")
		port = ""
	}
	if port != "" {
		var samples []int64
		for i := 0; i < 3; i++ {
			st := time.Now()
			conn, dErr := net.DialTimeout("tcp", net.JoinHostPort(host, port), 2500*time.Millisecond)
			if dErr == nil {
				_ = conn.Close()
				samples = append(samples, time.Since(st).Milliseconds())
			}
		}
		if len(samples) > 0 {
			sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
			return samples[len(samples)/2]
		}
		return 0
	}
	if runtime.GOOS == "linux" {
		if out, pErr := exec.Command("ping", "-c", "3", "-W", "2", "-q", host).Output(); pErr == nil {
			if m := surfsharkIKEv2PingAvgRe.FindStringSubmatch(string(out)); len(m) == 2 {
				if avg, fErr := strconv.ParseFloat(m[1], 64); fErr == nil && avg > 0 {
					return int64(avg + 0.5)
				}
			}
		}
	}
	for _, p := range []string{"443", "80", "22"} {
		st := time.Now()
		conn, dErr := net.DialTimeout("tcp", net.JoinHostPort(host, p), 2*time.Second)
		if dErr == nil {
			_ = conn.Close()
			return time.Since(st).Milliseconds()
		}
	}
	return 0
}

// TestIKEv2Tunnel runs real-packet RTT/jitter, 64KB MTU, download speed, and optional Iran relay ping tests over xfrmN.
func (s *SurfsharkService) TestIKEv2Tunnel(outboundTag string, iranRelayAddr string) (*SurfsharkIKEv2TestResult, error) {
	tag := strings.TrimSpace(outboundTag)
	creds, err := s.GetData()
	if err != nil {
		return nil, err
	}
	var target *SurfsharkIKEv2Tunnel
	for i := range creds.IKEv2.Tunnels {
		if creds.IKEv2.Tunnels[i].OutboundTag == tag {
			target = &creds.IKEv2.Tunnels[i]
			break
		}
	}
	if target == nil {
		return nil, common.NewError("IKEv2 tunnel not found")
	}
	iranAddr := strings.TrimSpace(iranRelayAddr)
	if iranAddr == "" {
		if len(creds.IranServers) > 0 && strings.TrimSpace(creds.IranServers[0].Address) != "" {
			iranAddr = strings.TrimSpace(creds.IranServers[0].Address)
		} else {
			iranAddr = strings.TrimSpace(creds.IranServerAddr)
		}
	}
	res := &SurfsharkIKEv2TestResult{
		OutboundTag: target.OutboundTag,
		VirtualIP:   target.VirtualIP,
		ExitIP:      target.ExitIP,
	}
	if runtime.GOOS != "linux" {
		res.Message = "Live tunnel test is only available on Linux servers"
		return res, nil
	}
	ipOut, err := exec.Command("curl", "-4", "--interface", target.InterfaceName, "-s", "--max-time", "8", "https://api.ipify.org").Output()
	if err == nil && strings.TrimSpace(string(ipOut)) != "" {
		res.Connected = true
		res.ExitIP = strings.TrimSpace(string(ipOut))
		target.ExitIP = res.ExitIP
		target.Status = "connected"
		target.LastError = ""
	} else {
		res.Connected = false
		res.Message = "No response via " + target.InterfaceName
		target.Status = "error"
		target.LastError = res.Message
	}
	if res.Connected {
		// 1. Real 4-packet HTTP 204 RTT & jitter over xfrmN
		var rtts []int64
		for i := 0; i < 4; i++ {
			tOut, tErr := exec.Command("curl", "-4", "--interface", target.InterfaceName, "-o", "/dev/null", "-s", "-w", "%{time_total}", "--max-time", "6", "https://www.google.com/generate_204").Output()
			if tErr == nil {
				if sec, pErr := strconv.ParseFloat(strings.TrimSpace(string(tOut)), 64); pErr == nil && sec > 0 {
					rtts = append(rtts, int64(sec*1000+0.5))
				}
			}
		}
		if len(rtts) > 0 {
			var sum, minV, maxV int64
			minV, maxV = rtts[0], rtts[0]
			for _, v := range rtts {
				sum += v
				if v < minV {
					minV = v
				}
				if v > maxV {
					maxV = v
				}
			}
			res.LatencyMs = sum / int64(len(rtts))
			res.JitterMs = maxV - minV
		}

		// 2. Real 64KB packet test (checks fragmentation / MTU health)
		pktOut, pktErr := exec.Command("curl", "-4", "--interface", target.InterfaceName, "-o", "/dev/null", "-s", "-w", "%{size_download}", "--max-time", "8", "https://speed.cloudflare.com/__down?bytes=65536").Output()
		if pktErr == nil {
			if sz, pErr := strconv.ParseFloat(strings.TrimSpace(string(pktOut)), 64); pErr == nil && sz >= 65536 {
				res.Packet64kOK = true
			}
		}

		// 3. Real 2MB download speed test
		if spOut, spErr := exec.Command("curl", "-4", "--interface", target.InterfaceName, "-o", "/dev/null", "-s", "-w", "%{speed_download}", "--max-time", "12", "https://speed.cloudflare.com/__down?bytes=2097152").Output(); spErr == nil {
			if bps, pErr := strconv.ParseFloat(strings.TrimSpace(string(spOut)), 64); pErr == nil && bps > 0 {
				res.DownloadMbps = float64(int((bps*8/1_000_000)*100)) / 100
			}
		}

		// 4. Optional Iran relay ping -> estimated phone RTT
		if iranAddr != "" {
			res.IranPingMs = measureIranRelayPingMs(iranAddr)
			if res.IranPingMs > 0 {
				res.EstPhonePingMs = 20 + res.IranPingMs + res.LatencyMs
			}
		}

		ok64 := res.Packet64kOK
		target.LastPingMs = res.LatencyMs
		target.LastJitterMs = res.JitterMs
		target.LastIranPingMs = res.IranPingMs
		target.LastPhonePingMs = res.EstPhonePingMs
		target.LastPacket64kOK = &ok64
		target.LastDownloadMbps = res.DownloadMbps
	}
	target.UpdatedAt = time.Now().Unix()
	_ = s.saveCredentialsRaw(creds)
	return res, nil
}

// ProbeIKEv2Location temporarily brings up xfrm99 for one Surfshark location, runs real-packet tests, and cleans up.
// It never modifies Xray config or interrupts active tunnels.
func (s *SurfsharkService) ProbeIKEv2Location(req SurfsharkIKEv2ProbeRequest) (*SurfsharkIKEv2TestResult, error) {
	surfsharkIKEv2Mu.Lock()
	defer surfsharkIKEv2Mu.Unlock()

	creds, err := s.GetData()
	if err != nil {
		return nil, err
	}
	res := &SurfsharkIKEv2TestResult{
		ConnectionName: strings.TrimSpace(req.ConnectionName),
		CountryCode:    strings.ToUpper(strings.TrimSpace(req.CountryCode)),
		Location:       strings.TrimSpace(req.Location),
	}
	if res.ConnectionName == "" {
		return res, common.NewError("connectionName is required")
	}
	if strings.TrimSpace(creds.IKEv2.Username) == "" || strings.TrimSpace(creds.IKEv2.Password) == "" {
		return res, common.NewError("please save Surfshark IKEv2 username and password first")
	}
	if runtime.GOOS != "linux" {
		res.Message = "Live location probe is only available on Linux servers"
		return res, nil
	}

	probe := SurfsharkIKEv2Tunnel{
		ID:             "probe",
		OutboundTag:    "ss-ikev2-probe",
		ConnectionName: res.ConnectionName,
		CountryCode:    res.CountryCode,
		Location:       res.Location,
		IfID:           99,
		InterfaceName:  "xfrm99",
		TableID:        199,
		RulePriority:   299,
	}
	defer tearDownIKEv2Linux(probe)

	if err := bringUpIKEv2Linux(&probe, creds.IKEv2); err != nil {
		res.Connected = false
		res.Message = err.Error()
		return res, nil
	}
	res.Connected = true
	res.VirtualIP = probe.VirtualIP
	res.ExitIP = probe.ExitIP

	var rtts []int64
	for i := 0; i < 4; i++ {
		tOut, tErr := exec.Command("curl", "-4", "--interface", probe.InterfaceName, "-o", "/dev/null", "-s", "-w", "%{time_total}", "--max-time", "6", "https://www.google.com/generate_204").Output()
		if tErr == nil {
			if sec, pErr := strconv.ParseFloat(strings.TrimSpace(string(tOut)), 64); pErr == nil && sec > 0 {
				rtts = append(rtts, int64(sec*1000+0.5))
			}
		}
	}
	if len(rtts) > 0 {
		var sum, minV, maxV int64
		minV, maxV = rtts[0], rtts[0]
		for _, v := range rtts {
			sum += v
			if v < minV {
				minV = v
			}
			if v > maxV {
				maxV = v
			}
		}
		res.LatencyMs = sum / int64(len(rtts))
		res.JitterMs = maxV - minV
	}

	pktOut, pktErr := exec.Command("curl", "-4", "--interface", probe.InterfaceName, "-o", "/dev/null", "-s", "-w", "%{size_download}", "--max-time", "8", "https://speed.cloudflare.com/__down?bytes=65536").Output()
	if pktErr == nil {
		if sz, pErr := strconv.ParseFloat(strings.TrimSpace(string(pktOut)), 64); pErr == nil && sz >= 65536 {
			res.Packet64kOK = true
		}
	}

	if spOut, spErr := exec.Command("curl", "-4", "--interface", probe.InterfaceName, "-o", "/dev/null", "-s", "-w", "%{speed_download}", "--max-time", "12", "https://speed.cloudflare.com/__down?bytes=2097152").Output(); spErr == nil {
		if bps, pErr := strconv.ParseFloat(strings.TrimSpace(string(spOut)), 64); pErr == nil && bps > 0 {
			res.DownloadMbps = float64(int((bps*8/1_000_000)*100)) / 100
		}
	}

	if res.LatencyMs == 0 && !res.Packet64kOK && res.DownloadMbps == 0 {
		res.Connected = false
		res.EstPhonePingMs = 0
		res.Message = "No traffic via xfrm99"
		return res, nil
	}

	iranAddr := strings.TrimSpace(req.IranRelayAddr)
	if iranAddr == "" {
		if len(creds.IranServers) > 0 && strings.TrimSpace(creds.IranServers[0].Address) != "" {
			iranAddr = strings.TrimSpace(creds.IranServers[0].Address)
		} else {
			iranAddr = strings.TrimSpace(creds.IranServerAddr)
		}
	}
	if iranAddr != "" {
		res.IranPingMs = measureIranRelayPingMs(iranAddr)
		if res.IranPingMs > 0 {
			res.EstPhonePingMs = 20 + res.IranPingMs + res.LatencyMs
		}
	}
	return res, nil
}

func isIKEv2TunnelHealthyLinux(t SurfsharkIKEv2Tunnel) bool {
	if runtime.GOOS != "linux" {
		return true
	}
	if t.InterfaceName == "" || t.ID == "" || t.TableID <= 0 {
		return false
	}
	if err := exec.Command("ip", "link", "show", "dev", t.InterfaceName).Run(); err != nil {
		return false
	}
	addrOut, err := exec.Command("ip", "-4", "addr", "show", "dev", t.InterfaceName).Output()
	if err != nil || !strings.Contains(string(addrOut), "10.") {
		return false
	}
	routeOut, err := exec.Command("ip", "route", "show", "table", strconv.Itoa(t.TableID)).Output()
	if err != nil || !strings.Contains(string(routeOut), "default") {
		return false
	}
	sasOut, err := exec.Command("swanctl", "--list-sas", "--ike", "kashinet-"+t.ID).Output()
	if err != nil || !strings.Contains(string(sasOut), "ESTABLISHED") {
		return false
	}
	return true
}

// WatchdogIKEv2Tunnels restores any saved IKEv2 xfrmN tunnels missing after a reboot or dropped connection.
func (s *SurfsharkService) WatchdogIKEv2Tunnels() {
	if runtime.GOOS != "linux" {
		return
	}
	if !surfsharkIKEv2Mu.TryLock() {
		return
	}
	defer surfsharkIKEv2Mu.Unlock()

	creds, err := s.GetData()
	if err != nil || len(creds.IKEv2.Tunnels) == 0 {
		return
	}
	if strings.TrimSpace(creds.IKEv2.Username) == "" || strings.TrimSpace(creds.IKEv2.Password) == "" {
		return
	}

	changed := false
	for i := range creds.IKEv2.Tunnels {
		t := &creds.IKEv2.Tunnels[i]
		if isIKEv2TunnelHealthyLinux(*t) {
			continue
		}
		if err := bringUpIKEv2Linux(t, creds.IKEv2); err != nil {
			t.Status = "error"
			t.LastError = err.Error()
		}
		t.UpdatedAt = time.Now().Unix()
		changed = true
	}
	if changed {
		_ = s.saveCredentialsRaw(creds)
	}

	// Periodic speed ranking for active IKEv2 balancer
	if creds.IKEv2.Balancer.Enabled && creds.IKEv2.Balancer.AutoSpeedIntervalMin > 0 {
		interval := time.Duration(creds.IKEv2.Balancer.AutoSpeedIntervalMin) * time.Minute
		if time.Since(time.Unix(creds.IKEv2.Balancer.LastSpeedCheckAt, 0)) >= interval {
			var bestTag string
			var bestSpeed float64
			allowed := make(map[string]bool)
			for _, tg := range creds.IKEv2.Balancer.OutboundTags {
				allowed[tg] = true
			}
			for i := range creds.IKEv2.Tunnels {
				t := &creds.IKEv2.Tunnels[i]
				if len(allowed) > 0 && !allowed[t.OutboundTag] {
					continue
				}
				if strings.HasPrefix(t.OutboundTag, surfsharkIKEv2YTTagPrefix) {
					continue
				}
				if spOut, spErr := exec.Command("curl", "-4", "--interface", t.InterfaceName, "-o", "/dev/null", "-s", "-w", "%{speed_download}", "--max-time", "10", "https://speed.cloudflare.com/__down?bytes=2097152").Output(); spErr == nil {
					if bps, pErr := strconv.ParseFloat(strings.TrimSpace(string(spOut)), 64); pErr == nil && bps > 0 {
						mbps := float64(int((bps*8/1_000_000)*100)) / 100
						t.LastDownloadMbps = mbps
						if mbps > bestSpeed {
							bestSpeed = mbps
							bestTag = t.OutboundTag
						}
					}
				}
			}
			creds.IKEv2.Balancer.LastSpeedCheckAt = time.Now().Unix()
			if bestTag != "" && bestTag != creds.IKEv2.Balancer.ActiveFastestTag {
				creds.IKEv2.Balancer.ActiveFastestTag = bestTag
				if tpl, tErr := s.GetXrayConfigTemplate(); tErr == nil {
					var cfg map[string]any
					if json.Unmarshal([]byte(tpl), &cfg) == nil {
						if routing, ok := cfg["routing"].(map[string]any); ok {
							if rawBal, ok := routing["balancers"].([]any); ok {
								for _, b := range rawBal {
									if bm, ok := b.(map[string]any); ok && bm["tag"] == surfsharkIKEv2BalancerTag {
										bm["fallbackTag"] = bestTag
									}
								}
							}
						}
						if updatedTpl, mErr := json.MarshalIndent(cfg, "", "  "); mErr == nil {
							_ = s.SaveXrayConfigTemplate(string(updatedTpl))
						}
					}
				}
			}
			_ = s.saveCredentialsRaw(creds)
		}
	}
}

func ensureIKEv2Observatory(cfg map[string]any) {
	obsCfg, _ := cfg["observatory"].(map[string]any)
	if obsCfg == nil {
		cfg["observatory"] = map[string]any{
			"subjectSelector":   []string{surfsharkIKEv2TagPrefix},
			"probeURL":          "https://www.google.com/generate_204",
			"probeInterval":     "15s",
			"enableConcurrency": true,
		}
		return
	}
	var sels []string
	found := false
	if rawSel, ok := obsCfg["subjectSelector"].([]any); ok {
		for _, v := range rawSel {
			if sv, ok := v.(string); ok {
				sels = append(sels, sv)
				if sv == surfsharkIKEv2TagPrefix {
					found = true
				}
			}
		}
	}
	if !found {
		obsCfg["subjectSelector"] = append(sels, surfsharkIKEv2TagPrefix)
	}
}

// SetupIKEv2Balancer configures a zero-disconnect leastPing balancer across multiple IKEv2 outbounds for selected inbounds.
func (s *SurfsharkService) SetupIKEv2Balancer(req SurfsharkIKEv2BalancerRequest) (*SurfsharkIKEv2BalancerConfig, error) {
	surfsharkIKEv2Mu.Lock()
	defer surfsharkIKEv2Mu.Unlock()

	creds, err := s.GetData()
	if err != nil {
		return nil, err
	}
	tpl, err := s.GetXrayConfigTemplate()
	if err != nil {
		return nil, err
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(tpl), &cfg); err != nil {
		return nil, err
	}
	routing, _ := cfg["routing"].(map[string]any)
	if routing == nil {
		routing = map[string]any{"domainStrategy": "AsIs", "rules": []any{}}
		cfg["routing"] = routing
	}

	// Remove previous ss-ikev2-auto balancer and rule.
	if rawBal, ok := routing["balancers"].([]any); ok {
		nextBal := make([]any, 0, len(rawBal))
		for _, b := range rawBal {
			if bm, ok := b.(map[string]any); ok && bm["tag"] == surfsharkIKEv2BalancerTag {
				continue
			}
			nextBal = append(nextBal, b)
		}
		routing["balancers"] = nextBal
	}
	if rawRules, ok := routing["rules"].([]any); ok {
		nextRules := make([]any, 0, len(rawRules))
		for _, r := range rawRules {
			if rm, ok := r.(map[string]any); ok {
				if bt, _ := rm["balancerTag"].(string); bt == surfsharkIKEv2BalancerTag {
					continue
				}
			}
			nextRules = append(nextRules, r)
		}
		routing["rules"] = nextRules
	}

	if !req.Enabled {
		creds.IKEv2.Balancer = SurfsharkIKEv2BalancerConfig{Enabled: false, UpdatedAt: time.Now().Unix()}
		if updatedTpl, err := json.MarshalIndent(cfg, "", "  "); err == nil {
			_ = s.SaveXrayConfigTemplate(string(updatedTpl))
		}
		_ = s.saveCredentialsRaw(creds)
		xraySvc := &service.XrayService{}
		if err := xraySvc.RestartXray(false); err != nil {
			xraySvc.SetToNeedRestart()
		}
		return &creds.IKEv2.Balancer, nil
	}

	// Pick selected outbounds (or all non-YT IKEv2 tunnels).
	var candidates []SurfsharkIKEv2Tunnel
	wanted := make(map[string]bool)
	for _, tg := range req.OutboundTags {
		if strings.TrimSpace(tg) != "" {
			wanted[strings.TrimSpace(tg)] = true
		}
	}
	for _, t := range creds.IKEv2.Tunnels {
		if strings.HasPrefix(t.OutboundTag, surfsharkIKEv2YTTagPrefix) {
			continue
		}
		if len(wanted) > 0 && !wanted[t.OutboundTag] {
			continue
		}
		candidates = append(candidates, t)
	}
	if len(candidates) == 0 {
		return nil, common.NewError("please create at least one IKEv2 tunnel first")
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].LastDownloadMbps != candidates[j].LastDownloadMbps {
			return candidates[i].LastDownloadMbps > candidates[j].LastDownloadMbps
		}
		pi, pj := candidates[i].LastPingMs, candidates[j].LastPingMs
		if pi == 0 {
			pi = 9999
		}
		if pj == 0 {
			pj = 9999
		}
		return pi < pj
	})

	selectedTags := make([]string, 0, len(candidates))
	for _, c := range candidates {
		selectedTags = append(selectedTags, c.OutboundTag)
	}
	fastestTag := selectedTags[0]
	inboundTags := resolveInboundTagsByIDs(req.TargetInboundIDs)

	rawBal, _ := routing["balancers"].([]any)
	rawBal = append(rawBal, map[string]any{
		"tag":         surfsharkIKEv2BalancerTag,
		"selector":    selectedTags,
		"strategy":    map[string]any{"type": "leastPing"},
		"fallbackTag": fastestTag,
	})
	routing["balancers"] = rawBal
	ensureIKEv2Observatory(cfg)

	rawRules, _ := routing["rules"].([]any)
	if len(inboundTags) > 0 {
		balRule := map[string]any{
			"type":        "field",
			"inboundTag":  inboundTags,
			"balancerTag": surfsharkIKEv2BalancerTag,
		}
		routing["rules"] = append([]any{balRule}, rawRules...)
	}

	updatedTpl, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := s.SaveXrayConfigTemplate(string(updatedTpl)); err != nil {
		return nil, err
	}

	creds.IKEv2.Balancer = SurfsharkIKEv2BalancerConfig{
		Enabled:              true,
		TargetInboundIDs:     req.TargetInboundIDs,
		InboundTags:          inboundTags,
		OutboundTags:         selectedTags,
		AutoSpeedIntervalMin: req.AutoSpeedIntervalMin,
		ActiveFastestTag:     fastestTag,
		UpdatedAt:            time.Now().Unix(),
	}
	_ = s.saveCredentialsRaw(creds)

	xraySvc := &service.XrayService{}
	if err := xraySvc.RestartXray(false); err != nil {
		xraySvc.SetToNeedRestart()
	}
	return &creds.IKEv2.Balancer, nil
}

func probeIKEv2LocationLocked(creds *SurfsharkCredentials, connName, countryCode, location string) *SurfsharkIKEv2TestResult {
	res := &SurfsharkIKEv2TestResult{
		ConnectionName: connName,
		CountryCode:    countryCode,
		Location:       location,
	}
	if runtime.GOOS != "linux" {
		res.Connected = true
		return res
	}
	probe := SurfsharkIKEv2Tunnel{
		ID:             "probe",
		OutboundTag:    "ss-ikev2-probe",
		ConnectionName: connName,
		CountryCode:    countryCode,
		Location:       location,
		IfID:           99,
		InterfaceName:  "xfrm99",
		TableID:        199,
		RulePriority:   299,
	}
	defer tearDownIKEv2Linux(probe)
	if err := bringUpIKEv2Linux(&probe, creds.IKEv2); err != nil {
		res.Message = err.Error()
		return res
	}
	res.Connected = true
	res.ExitIP = probe.ExitIP
	if tOut, tErr := exec.Command("curl", "-4", "--interface", probe.InterfaceName, "-o", "/dev/null", "-s", "-w", "%{time_total}", "--max-time", "6", "https://www.google.com/generate_204").Output(); tErr == nil {
		if sec, pErr := strconv.ParseFloat(strings.TrimSpace(string(tOut)), 64); pErr == nil && sec > 0 {
			res.LatencyMs = int64(sec*1000 + 0.5)
		}
	}
	if spOut, spErr := exec.Command("curl", "-4", "--interface", probe.InterfaceName, "-o", "/dev/null", "-s", "-w", "%{speed_download}", "--max-time", "10", "https://speed.cloudflare.com/__down?bytes=2097152").Output(); spErr == nil {
		if bps, pErr := strconv.ParseFloat(strings.TrimSpace(string(spOut)), 64); pErr == nil && bps > 0 {
			res.DownloadMbps = float64(int((bps*8/1_000_000)*100)) / 100
		}
	}
	if res.LatencyMs == 0 && res.DownloadMbps == 0 {
		res.Connected = false
	}
	return res
}

// SetupIKEv2YouTubeAdFree auto-picks the fastest ad-free YouTube IKEv2 location and routes a dedicated inbound or geosite:youtube to it.
func (s *SurfsharkService) SetupIKEv2YouTubeAdFree(req SurfsharkIKEv2YouTubeRequest) (*SurfsharkIKEv2YouTubeConfig, error) {
	surfsharkIKEv2Mu.Lock()
	defer surfsharkIKEv2Mu.Unlock()

	creds, err := s.GetData()
	if err != nil {
		return nil, err
	}
	tpl, err := s.GetXrayConfigTemplate()
	if err != nil {
		return nil, err
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(tpl), &cfg); err != nil {
		return nil, err
	}

	// Clean previous ss-ikev2-yt-* tunnels, outbounds & rules.
	var keptTunnels []SurfsharkIKEv2Tunnel
	for _, t := range creds.IKEv2.Tunnels {
		if strings.HasPrefix(t.OutboundTag, surfsharkIKEv2YTTagPrefix) {
			tearDownIKEv2Linux(t)
			continue
		}
		keptTunnels = append(keptTunnels, t)
	}
	creds.IKEv2.Tunnels = keptTunnels

	if rawObs, ok := cfg["outbounds"].([]any); ok {
		nextObs := make([]any, 0, len(rawObs))
		for _, o := range rawObs {
			if m, ok := o.(map[string]any); ok {
				if tg, _ := m["tag"].(string); strings.HasPrefix(tg, surfsharkIKEv2YTTagPrefix) {
					continue
				}
			}
			nextObs = append(nextObs, o)
		}
		cfg["outbounds"] = nextObs
	}
	routing, _ := cfg["routing"].(map[string]any)
	if routing == nil {
		routing = map[string]any{"domainStrategy": "AsIs", "rules": []any{}}
		cfg["routing"] = routing
	}
	if rawRules, ok := routing["rules"].([]any); ok {
		nextRules := make([]any, 0, len(rawRules))
		for _, r := range rawRules {
			if rm, ok := r.(map[string]any); ok {
				if ot, _ := rm["outboundTag"].(string); strings.HasPrefix(ot, surfsharkIKEv2YTTagPrefix) {
					continue
				}
			}
			nextRules = append(nextRules, r)
		}
		routing["rules"] = nextRules
	}

	if !req.Enabled {
		creds.IKEv2.YouTubeAdFree = SurfsharkIKEv2YouTubeConfig{Enabled: false, UpdatedAt: time.Now().Unix()}
		if updatedTpl, err := json.MarshalIndent(cfg, "", "  "); err == nil {
			_ = s.SaveXrayConfigTemplate(string(updatedTpl))
		}
		_ = s.saveCredentialsRaw(creds)
		xraySvc := &service.XrayService{}
		if err := xraySvc.RestartXray(false); err != nil {
			xraySvc.SetToNeedRestart()
		}
		return &creds.IKEv2.YouTubeAdFree, nil
	}

	if strings.TrimSpace(creds.IKEv2.Username) == "" || strings.TrimSpace(creds.IKEv2.Password) == "" {
		return nil, common.NewError("please save Surfshark IKEv2 username and password first")
	}

	mode := req.Mode
	if mode != "inbound" && mode != "split" {
		mode = "inbound"
	}

	adFreeCandidates := []struct {
		Host string
		Code string
		Loc  string
	}{
		{"al-tia.prod.surfshark.com", "AL", "Tirana"},
		{"md-chi.prod.surfshark.com", "MD", "Chisinau"},
		{"ba-sjj.prod.surfshark.com", "BA", "Sarajevo"},
		{"am-evn.prod.surfshark.com", "AM", "Yerevan"},
	}

	chosenHost := strings.TrimSpace(req.ConnectionName)
	chosenCode := ""
	chosenLoc := chosenHost
	var bestPing int64
	var bestMbps float64

	if chosenHost == "" {
		for _, c := range adFreeCandidates {
			pr := probeIKEv2LocationLocked(creds, c.Host, c.Code, c.Loc)
			if !pr.Connected {
				continue
			}
			if chosenHost == "" || pr.DownloadMbps > bestMbps || (pr.DownloadMbps == bestMbps && pr.LatencyMs < bestPing) {
				chosenHost = c.Host
				chosenCode = c.Code
				chosenLoc = c.Loc
				bestPing = pr.LatencyMs
				bestMbps = pr.DownloadMbps
			}
		}
		if chosenHost == "" {
			chosenHost = "al-tia.prod.surfshark.com"
			chosenCode = "AL"
			chosenLoc = "Tirana"
		}
	} else {
		for _, c := range adFreeCandidates {
			if c.Host == chosenHost {
				chosenCode = c.Code
				chosenLoc = c.Loc
				break
			}
		}
	}

	slug := sanitizeIKEv2Slug(chosenHost)
	ifID := NextAvailableIKEv2IfID(creds.IKEv2.Tunnels)
	ytTag := surfsharkIKEv2YTTagPrefix + slug
	inboundTags := resolveInboundTagsByIDs(req.TargetInboundIDs)

	ytTunnel := SurfsharkIKEv2Tunnel{
		ID:               "yt-" + slug,
		OutboundTag:      ytTag,
		ConnectionName:   chosenHost,
		CountryCode:      chosenCode,
		Location:         chosenLoc,
		IfID:             ifID,
		InterfaceName:    fmt.Sprintf("xfrm%d", ifID),
		TableID:          surfsharkIKEv2TableOffset + ifID,
		RulePriority:     surfsharkIKEv2RuleOffset + ifID,
		LastPingMs:       bestPing,
		LastDownloadMbps: bestMbps,
		TargetInboundID:  req.TargetInboundIDs,
		InboundTags:      inboundTags,
		UpdatedAt:        time.Now().Unix(),
	}

	if err := bringUpIKEv2Linux(&ytTunnel, creds.IKEv2); err != nil {
		return nil, err
	}
	creds.IKEv2.Tunnels = append(creds.IKEv2.Tunnels, ytTunnel)

	rawObs, _ := cfg["outbounds"].([]any)
	rawObs = append(rawObs, BuildIKEv2FreedomOutbound(ytTunnel))
	cfg["outbounds"] = rawObs

	rawRules, _ := routing["rules"].([]any)
	var ytRule map[string]any
	if mode == "inbound" && len(inboundTags) > 0 {
		ytRule = map[string]any{
			"type":        "field",
			"inboundTag":  inboundTags,
			"outboundTag": ytTag,
		}
	} else {
		ytRule = map[string]any{
			"type":        "field",
			"domain":      []string{"geosite:youtube"},
			"outboundTag": ytTag,
		}
		if len(inboundTags) > 0 {
			ytRule["inboundTag"] = inboundTags
		}
	}
	routing["rules"] = append([]any{ytRule}, rawRules...)

	updatedTpl, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := s.SaveXrayConfigTemplate(string(updatedTpl)); err != nil {
		return nil, err
	}

	creds.IKEv2.YouTubeAdFree = SurfsharkIKEv2YouTubeConfig{
		Enabled:          true,
		Mode:             mode,
		TargetInboundIDs: req.TargetInboundIDs,
		InboundTags:      inboundTags,
		OutboundTag:      ytTag,
		ConnectionName:   chosenHost,
		Location:         chosenLoc,
		ExitIP:           ytTunnel.ExitIP,
		PingMs:           bestPing,
		DownloadMbps:     bestMbps,
		UpdatedAt:        time.Now().Unix(),
	}
	_ = s.saveCredentialsRaw(creds)

	xraySvc := &service.XrayService{}
	if err := xraySvc.RestartXray(false); err != nil {
		xraySvc.SetToNeedRestart()
	}
	return &creds.IKEv2.YouTubeAdFree, nil
}
