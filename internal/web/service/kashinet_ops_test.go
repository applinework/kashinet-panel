package service

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

func TestKashiNetOpsFailoverRoutingSwitch(t *testing.T) {
	setupResellerTestDB(t)
	settingSvc := &SettingService{}
	tpl := `{
  "outbounds": [{"tag":"ovpn-primary","protocol":"freedom"},{"tag":"ovpn-backup","protocol":"freedom"}],
  "routing": {"rules": [{"type":"field","domain":["geosite:openai"],"outboundTag":"ovpn-primary"}]}
}`
	if err := settingSvc.SaveXrayConfigTemplate(tpl); err != nil {
		t.Fatalf("save template: %v", err)
	}
	healthSvc := &OpsHealthService{}
	changed, err := healthSvc.SwitchOutboundRouting("ovpn-primary", "ovpn-backup")
	if err != nil {
		t.Fatalf("switch failed: %v", err)
	}
	if changed != 1 {
		t.Fatalf("expected 1 changed rule, got %d", changed)
	}
	got, _ := settingSvc.GetXrayConfigTemplate()
	if !strings.Contains(got, `"outboundTag": "ovpn-backup"`) {
		t.Fatalf("expected backup tag in routing, got: %s", got)
	}
}

func TestKashiNetOpsVisualBalancer(t *testing.T) {
	setupResellerTestDB(t)
	settingSvc := &SettingService{}
	if err := settingSvc.SaveXrayConfigTemplate(`{"outbounds":[{"tag":"a","protocol":"freedom"},{"tag":"b","protocol":"freedom"}],"routing":{"rules":[]}}`); err != nil {
		t.Fatalf("save template: %v", err)
	}
	svc := &OpsOutboundInspectorService{}
	err := svc.UpsertBalancer(OpsBalancerRequest{
		Tag:         "auto-eu",
		Selector:    []string{"a", "b"},
		Strategy:    "leastPing",
		FallbackTag: "b",
	})
	if err != nil {
		t.Fatalf("upsert balancer: %v", err)
	}
	list, err := svc.ListBalancers()
	if err != nil || len(list) != 1 || list[0].Tag != "auto-eu" || list[0].Strategy != "leastPing" {
		t.Fatalf("unexpected balancer list: %+v err=%v", list, err)
	}
	tpl, _ := settingSvc.GetXrayConfigTemplate()
	if !strings.Contains(tpl, `"observatory"`) {
		t.Fatalf("expected observatory to be auto-created for leastPing")
	}
	if err := svc.DeleteBalancer("auto-eu"); err != nil {
		t.Fatalf("delete balancer: %v", err)
	}
	list, _ = svc.ListBalancers()
	if len(list) != 0 {
		t.Fatalf("expected 0 balancers after delete, got %d", len(list))
	}
}

func TestKashiNetOpsDomainSwapAndCleanIPRotation(t *testing.T) {
	setupResellerTestDB(t)
	db := database.GetDB()
	inb := model.Inbound{
		Tag:            "inb-dom",
		Port:           443,
		Protocol:       model.VLESS,
		StreamSettings: `{"network":"ws","security":"tls","tlsSettings":{"serverName":"old.example.com"}}`,
	}
	_ = db.Create(&inb).Error
	host := model.Host{
		Remark:  "h1",
		Address: "old.example.com",
		SNI:     "old.example.com",
		Host:    "old.example.com",
	}
	_ = db.Create(&host).Error

	svc := &OpsDomainService{}
	res, err := svc.SwapDomain("old.example.com", "new.example.com")
	if err != nil {
		t.Fatalf("swap domain failed: %v", err)
	}
	if res.InboundsUpdated != 1 || res.HostsUpdated != 1 {
		t.Fatalf("unexpected swap counts: %+v", res)
	}

	links := []string{
		"vless://uuid@new.example.com:443?security=tls&sni=new.example.com&host=new.example.com#test1",
		"trojan://pass@new.example.com:443?sni=new.example.com#test2",
		"vmess://not-rotated",
	}
	rotated := ApplyCleanIPRotationWithConfig(links, OpsCleanIPConfig{
		Enabled:       true,
		Mode:          "round_robin",
		TargetDomains: []string{"new.example.com"},
		CleanIPs:      []string{"104.16.132.229", "172.64.150.10"},
	})
	if !strings.Contains(rotated[0], "@104.16.132.229:443") && !strings.Contains(rotated[0], "@172.64.150.10:443") {
		t.Fatalf("expected clean IP in rotated vless link, got: %s", rotated[0])
	}
	if !strings.Contains(rotated[0], "sni=new.example.com") {
		t.Fatalf("expected sni preserved, got: %s", rotated[0])
	}
	if rotated[2] != "vmess://not-rotated" {
		t.Fatalf("expected non-matching protocol untouched, got: %s", rotated[2])
	}
}

func TestKashiNetOpsAntiAbuseSteppedAction(t *testing.T) {
	setupResellerTestDB(t)
	db := database.GetDB()
	_ = db.Create(&xray.ClientTraffic{Email: "abuser@test", Enable: true}).Error
	now := time.Now().Unix()
	ipsJSON, _ := json.Marshal([]model.ClientIpEntry{
		{IP: "1.1.1.1", Timestamp: now},
		{IP: "2.2.2.2", Timestamp: now},
		{IP: "3.3.3.3", Timestamp: now},
		{IP: "4.4.4.4", Timestamp: now},
	})
	_ = db.Create(&model.InboundClientIps{ClientEmail: "abuser@test", Ips: string(ipsJSON)}).Error

	svc := &OpsAntiAbuseService{}
	_ = svc.SaveConfig(OpsAntiAbuseConfig{
		Enabled:            true,
		DefaultMaxIPs:      2,
		TelegramAlert:      false,
		TempDisableMinutes: 10,
		AutoBanStrikes:     2,
	})
	// Strike 1 -> warned
	svc.RunAntiAbuseCheck()
	snap, _ := svc.GetLiveAbuseSnapshot()
	if len(snap.LiveClients) != 1 || snap.LiveClients[0].State != "warned" {
		t.Fatalf("expected warned on strike 1, got %+v", snap.LiveClients)
	}
	// Strike 2 -> banned
	svc.RunAntiAbuseCheck()
	var tr xray.ClientTraffic
	_ = db.Where("email = ?", "abuser@test").First(&tr).Error
	if tr.Enable {
		t.Fatalf("expected client disabled on strike 2")
	}
	// Manual unban
	if err := svc.UnbanClient("abuser@test"); err != nil {
		t.Fatalf("unban failed: %v", err)
	}
	_ = db.Where("email = ?", "abuser@test").First(&tr).Error
	if !tr.Enable {
		t.Fatalf("expected client re-enabled after unban")
	}
}
