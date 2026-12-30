package integration

import (
	"strings"
	"testing"
)

func TestIKEv2EmbeddedRootCAValid(t *testing.T) {
	ca, err := EffectiveIKEv2CACert(SurfsharkIKEv2Config{})
	if err != nil {
		t.Fatalf("expected embedded Surfshark Root CA to be valid, got: %v", err)
	}
	if !strings.Contains(ca, "BEGIN CERTIFICATE") {
		t.Fatalf("expected PEM certificate block")
	}
}

func TestIKEv2CustomCAValidation(t *testing.T) {
	if _, err := EffectiveIKEv2CACert(SurfsharkIKEv2Config{CustomCACert: "not-a-cert"}); err == nil {
		t.Fatalf("expected invalid custom CA PEM to be rejected")
	}
	ca, err := EffectiveIKEv2CACert(SurfsharkIKEv2Config{CustomCACert: surfsharkDefaultIKEv2RootCA})
	if err != nil {
		t.Fatalf("expected valid custom CA PEM to be accepted, got: %v", err)
	}
	if !strings.Contains(ca, "BEGIN CERTIFICATE") {
		t.Fatalf("expected PEM block in custom CA output")
	}
}

func TestNextAvailableIKEv2IfID(t *testing.T) {
	if got := NextAvailableIKEv2IfID(nil); got != 42 {
		t.Fatalf("expected first ifId 42, got %d", got)
	}
	got := NextAvailableIKEv2IfID([]SurfsharkIKEv2Tunnel{{IfID: 42}, {IfID: 43}})
	if got != 44 {
		t.Fatalf("expected next ifId 44, got %d", got)
	}
}

func TestBuildIKEv2FreedomOutboundAndSwanctlConf(t *testing.T) {
	tunnel := SurfsharkIKEv2Tunnel{
		ID:             "de-fra",
		OutboundTag:    "ss-ikev2-de-fra",
		ConnectionName: "de-fra.prod.surfshark.com",
		IfID:           42,
		InterfaceName:  "xfrm42",
	}
	ob := BuildIKEv2FreedomOutbound(tunnel)
	if ob["tag"] != "ss-ikev2-de-fra" || ob["protocol"] != "freedom" {
		t.Fatalf("unexpected outbound header: %#v", ob)
	}
	ss, _ := ob["streamSettings"].(map[string]any)
	sock, _ := ss["sockopt"].(map[string]any)
	if sock["interface"] != "xfrm42" {
		t.Fatalf("expected sockopt.interface=xfrm42, got %#v", sock["interface"])
	}

	conf := RenderSurfsharkIKEv2SwanctlConf(tunnel, "user123", `pass"word`, "172.239.252.207")
	for _, want := range []string{"local_addrs = 172.239.252.207", "mobike = no", "if_id_in = 42", "if_id_out = 42", "eap_id = user123", "remote_addrs = de-fra.prod.surfshark.com", `secret = "pass\"word"`} {
		if !strings.Contains(conf, want) {
			t.Fatalf("expected swanctl conf to contain %q, got:\n%s", want, conf)
		}
	}
}
