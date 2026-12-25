package service

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestKashiNetDeviceMonitorSubAndCopiedConfig(t *testing.T) {
	setupBulkDB(t)

	// 1. Hardware headers (Happ / Hiddify / Streisand)
	h1 := http.Header{}
	h1.Set("User-Agent", "Happ/2.1.0")
	h1.Set("X-HWID", "abcdef123456")
	h1.Set("X-Device-Model", "SM-S928B")
	h1.Set("X-Device-OS", "Android")
	h1.Set("X-Ver-OS", "14")
	m1 := ParseDeviceHeaders(h1, "", "", "")
	if m1.DeviceModel != "Samsung SM-S928B" || m1.AppName != "Happ" || !m1.HasHWID {
		t.Fatalf("unexpected meta1: %+v", m1)
	}

	// 2. Android User-Agent Build token
	h2 := http.Header{}
	h2.Set("User-Agent", "Mozilla/5.0 (Linux; Android 14; 23127PN0CG Build/UKQ1.230804.001) Chrome/126.0")
	m2 := ParseDeviceHeaders(h2, "", "", "")
	if m2.DeviceModel != "Xiaomi 23127PN0CG" {
		t.Fatalf("expected Xiaomi 23127PN0CG, got %+v", m2)
	}

	// 3. Minimal v2rayNG with no model -> must stay empty (no fake model)
	h3 := http.Header{}
	h3.Set("User-Agent", "v2rayNG/1.9.15")
	m3 := ParseDeviceHeaders(h3, "", "", "")
	if m3.AppName != "v2rayNG" || m3.DeviceModel != "" {
		t.Fatalf("expected honest empty model for v2rayNG, got %+v", m3)
	}

	// 4. End-to-end separation: sub_verified vs copied_direct
	db := database.GetDB()
	_ = db.Create(&model.ClientRecord{Email: "ali@test", SubID: "sub123"}).Error
	now := time.Now().Unix()
	ipsJSON, _ := json.Marshal([]model.ClientIpEntry{
		{IP: "5.110.10.20", Timestamp: now},
		{IP: "91.98.50.60", Timestamp: now},
	})
	_ = db.Create(&model.InboundClientIps{ClientEmail: "ali@test", Ips: string(ipsJSON)}).Error

	mon := &DeviceMonitorService{}
	mon.RecordSubEvent("sub123", "sub_fetch", "5.110.10.20", h1, "", "", "")

	snap, err := mon.GetSnapshot("ali")
	if err != nil {
		t.Fatalf("snapshot failed: %v", err)
	}
	if snap.TotalCopiedDirectConnections != 1 || snap.TotalLiveIPs != 2 || snap.TotalSubDevices != 1 {
		t.Fatalf("unexpected snapshot stats: %+v", snap)
	}
}

func TestKashiNetOpenVPNMultiRemoteAndSubToken(t *testing.T) {
	setupBulkDB(t)
	svc := &OpenVPNInboundService{}
	inb, err := svc.Create(OpenVPNInboundRequest{
		Tag:               "ovpn-mr",
		Enabled:           true,
		Listen:            "0.0.0.0",
		Port:              1194,
		Proto:             "udp",
		ShareAddrStrategy: "custom",
		ShareAddr:         "ovpn.example.com",
		BackupEndpoints:   "185.10.10.2:1194\n185.10.10.3:443",
	})
	if err != nil {
		t.Fatalf("create inbound: %v", err)
	}
	cli, err := svc.AddClient(inb.Id, OpenVPNInboundClientRequest{Name: "reza", Enabled: true})
	if err != nil {
		t.Fatalf("add client: %v", err)
	}
	if cli.SubToken == "" {
		t.Fatalf("expected auto-generated SubToken")
	}
	prof, err := svc.GetClientOVPNByToken(cli.SubToken, "fallback.example.com")
	if err != nil {
		t.Fatalf("get by token: %v", err)
	}
	if !strings.Contains(prof.Content, "remote ovpn.example.com 1194") ||
		!strings.Contains(prof.Content, "remote 185.10.10.2 1194") ||
		!strings.Contains(prof.Content, "remote 185.10.10.3 443") {
		t.Fatalf("missing multi-remote lines in .ovpn:\n%s", prof.Content)
	}
}
