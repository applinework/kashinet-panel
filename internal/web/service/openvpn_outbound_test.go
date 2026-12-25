package service

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestKashiNetOpenVPNSanitizeConfig(t *testing.T) {
	raw := `
client
proto udp
remote vpn.example.com 1194
dev tun
redirect-gateway def1
script-security 2
up /tmp/evil.sh
down /tmp/evil2.sh
plugin /tmp/evil.so
daemon
<ca>
-----BEGIN CERTIFICATE-----
DEMO
-----END CERTIFICATE-----
</ca>
`
	sanitized, err := SanitizeOVPNConfig(raw, "ovpn3", "/etc/x-ui/openvpn/ovpn-3.auth")
	if err != nil {
		t.Fatalf("SanitizeOVPNConfig: %v", err)
	}
	for _, forbidden := range []string{"/tmp/evil.sh", "/tmp/evil2.sh", "/tmp/evil.so", "redirect-gateway def1", "daemon"} {
		if strings.Contains(sanitized, forbidden) {
			t.Fatalf("expected forbidden directive %q to be stripped", forbidden)
		}
	}
	for _, required := range []string{"remote vpn.example.com 1194", "dev ovpn3", "dev-type tun", "route-nopull", "script-security 1", "auth-user-pass /etc/x-ui/openvpn/ovpn-3.auth", "<ca>", "DEMO", "</ca>"} {
		if !strings.Contains(sanitized, required) {
			t.Fatalf("expected %q in sanitized config, got:\n%s", required, sanitized)
		}
	}
}

func TestKashiNetOpenVPNXrayOutboundSync(t *testing.T) {
	tpl := `{"outbounds":[{"tag":"direct","protocol":"freedom"}]}`
	updated, err := UpsertOpenVPNXrayOutbound(tpl, "ovpn-de", "ovpn1", "10.8.0.2")
	if err != nil {
		t.Fatalf("UpsertOpenVPNXrayOutbound: %v", err)
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(updated), &cfg); err != nil {
		t.Fatalf("unmarshal updated: %v", err)
	}
	obs, _ := cfg["outbounds"].([]any)
	if len(obs) != 2 {
		t.Fatalf("expected 2 outbounds, got %d", len(obs))
	}
	ovpn := obs[1].(map[string]any)
	if ovpn["tag"] != "ovpn-de" || ovpn["sendThrough"] != "10.8.0.2" {
		t.Fatalf("unexpected openvpn outbound: %+v", ovpn)
	}

	removed, err := RemoveOpenVPNXrayOutbound(updated, "ovpn-de")
	if err != nil {
		t.Fatalf("RemoveOpenVPNXrayOutbound: %v", err)
	}
	var cfg2 map[string]any
	_ = json.Unmarshal([]byte(removed), &cfg2)
	if len(cfg2["outbounds"].([]any)) != 1 {
		t.Fatalf("expected 1 outbound after remove")
	}
}
