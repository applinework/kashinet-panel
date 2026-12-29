package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	wgutil "github.com/mhsanaei/3x-ui/v3/internal/util/wireguard"
)

func TestParseSurfsharkInputRawKeyAndConf(t *testing.T) {
	priv, pub, err := wgutil.GenerateWireguardKeypair()
	if err != nil {
		t.Fatalf("GenerateWireguardKeypair: %v", err)
	}

	creds, err := ParseSurfsharkInput(priv, "tunneled")
	if err != nil {
		t.Fatalf("raw key parse failed: %v", err)
	}
	if creds.PublicKey != pub {
		t.Fatalf("public key mismatch: got %q want %q", creds.PublicKey, pub)
	}
	if creds.RecommendedMTU != surfsharkDefaultMTU {
		t.Fatalf("expected tunneled MTU %d, got %d", surfsharkDefaultMTU, creds.RecommendedMTU)
	}

	conf := "[Interface]\nPrivateKey = " + priv + "\nAddress = 10.14.0.2/16\nDNS = 162.252.172.57, 149.154.159.92\nMTU = 1360\n[Peer]\nPublicKey = abc\nEndpoint = tr-ist.prod.surfshark.com:51820\n"
	creds2, err := ParseSurfsharkInput(conf, "direct")
	if err != nil {
		t.Fatalf("conf parse failed: %v", err)
	}
	if creds2.Address != "10.14.0.2/16" {
		t.Fatalf("unexpected address: %q", creds2.Address)
	}
	if creds2.RecommendedMTU != 1360 {
		t.Fatalf("expected conf MTU 1360, got %d", creds2.RecommendedMTU)
	}
	if len(creds2.DNS) != 2 {
		t.Fatalf("expected 2 DNS entries, got %v", creds2.DNS)
	}
}

func TestSurfsharkGetClustersAndBuildOutbound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"id": "1", "country": "Germany", "countryCode": "DE", "location": "Frankfurt", "connectionName": "de-fra.prod.surfshark.com", "pubKey": "pubDE==", "load": 45},
			{"id": "2", "country": "Turkey", "countryCode": "TR", "location": "Istanbul", "connectionName": "tr-ist.prod.surfshark.com", "pubKey": "pubTR==", "load": 15},
		})
	}))
	defer srv.Close()

	oldBase := surfsharkAPIBase
	surfsharkAPIBase = srv.URL
	defer func() { surfsharkAPIBase = oldBase }()

	svc := &SurfsharkService{}
	clusters, err := svc.GetClusters(true)
	if err != nil {
		t.Fatalf("GetClusters failed: %v", err)
	}
	if len(clusters) != 2 || clusters[0].CountryCode != "TR" {
		t.Fatalf("expected TR sorted first by load, got %+v", clusters)
	}

	priv, _, _ := wgutil.GenerateWireguardKeypair()
	creds, _ := ParseSurfsharkInput(priv, "tunneled")
	if surfsharkDefaultMTU != 1360 {
		t.Fatalf("expected default tunneled MTU 1360, got %d", surfsharkDefaultMTU)
	}
	ob := BuildWireGuardOutbound(creds, clusters[0], "", 1360, 25, true)
	if ob["tag"] != "surfshark-tr-ist" || ob["protocol"] != "wireguard" {
		t.Fatalf("unexpected outbound: %+v", ob)
	}
	if ob["targetStrategy"] != nil {
		t.Fatalf("expected no targetStrategy on WireGuard outbound to avoid local poisoned DNS, got %+v", ob["targetStrategy"])
	}
	ss := ob["streamSettings"].(map[string]any)
	sockopt := ss["sockopt"].(map[string]any)
	if sockopt["domainStrategy"] != "UseIPv4" {
		t.Fatalf("expected sockopt.domainStrategy UseIPv4, got %+v", sockopt["domainStrategy"])
	}
	if ip := surfsharkEmbeddedIPs()["tr-ist.prod.surfshark.com"]; ip == "" {
		t.Fatalf("expected embedded resolved IP for tr-ist.prod.surfshark.com")
	}
}

func TestSurfsharkScanAllAndIranScore(t *testing.T) {
	all := []SurfsharkCluster{
		{CountryCode: "DE", ConnectionName: "de-fra.prod.surfshark.com", Load: 10},
		{CountryCode: "DE", ConnectionName: "de-ber.prod.surfshark.com", Load: 20},
		{CountryCode: "TR", ConnectionName: "tr-ist.prod.surfshark.com", Load: 15},
		{CountryCode: "BG", ConnectionName: "bg-sof.prod.surfshark.com", Load: 25},
	}
	picked := selectBenchmarkCandidates(all, SurfsharkBenchmarkRequest{ScanAllCountries: true, MaxServers: 50})
	if len(picked) != 3 {
		t.Fatalf("expected 3 unique countries, got %d", len(picked))
	}

	fastIran := SurfsharkServerBenchResult{Success: true, PingMs: 90, IranPingMs: 45, DownloadMbps: 60, FragmentationOK: true}
	slowIran := SurfsharkServerBenchResult{Success: true, PingMs: 30, IranPingMs: 280, DownloadMbps: 60, FragmentationOK: true}
	if computeServerScore(fastIran, true) <= computeServerScore(slowIran, true) {
		t.Fatalf("expected low Iran RTT to outscore high Iran RTT")
	}
}

func TestVlessRouteRangeAvoidsUUIDv4(t *testing.T) {
	if r := vlessRouteForIndex(0); r != "101" {
		t.Fatalf("expected route 101, got %s", r)
	}
	if SetupPerUserDefaultMode("") != "clean_single" {
		t.Fatalf("expected default mode clean_single")
	}
}

func TestComputeServerScorePrioritizesLowPing(t *testing.T) {
	fast := SurfsharkServerBenchResult{Success: true, PingMs: 25, DownloadMbps: 60, FragmentationOK: true}
	mid := SurfsharkServerBenchResult{Success: true, PingMs: 75, DownloadMbps: 75, FragmentationOK: true}
	slow := SurfsharkServerBenchResult{Success: true, PingMs: 240, DownloadMbps: 80, FragmentationOK: true}

	if computeServerScore(fast, false) <= computeServerScore(mid, false) {
		t.Fatalf("expected 25ms/60Mbps (%.1f) to outscore 75ms/75Mbps (%.1f)",
			computeServerScore(fast, false), computeServerScore(mid, false))
	}
	if computeServerScore(mid, false) <= computeServerScore(slow, false) {
		t.Fatalf("expected 75ms/75Mbps (%.1f) to outscore 240ms/80Mbps (%.1f)",
			computeServerScore(mid, false), computeServerScore(slow, false))
	}

	deadDeep := SurfsharkServerBenchResult{Success: true, DeepProbed: true, PingMs: 16, DownloadMbps: 0, FragmentationOK: false}
	healthyDeep := SurfsharkServerBenchResult{Success: true, DeepProbed: true, PingMs: 28, DownloadMbps: 55, FragmentationOK: true}
	if computeServerScore(healthyDeep, false) <= computeServerScore(deadDeep, false) {
		t.Fatalf("expected healthy deep-probed exit (%.1f) to outscore 0-Mbps exit (%.1f)",
			computeServerScore(healthyDeep, false), computeServerScore(deadDeep, false))
	}
}

func TestSelectBenchmarkCandidatesPrioritizesPrimaryHubs(t *testing.T) {
	all := []SurfsharkCluster{
		{CountryCode: "FR", ConnectionName: "fr-bod.prod.surfshark.com", Load: 10},
		{CountryCode: "FR", ConnectionName: "fr-mrs.prod.surfshark.com", Load: 12},
		{CountryCode: "IT", ConnectionName: "it-rom.prod.surfshark.com", Load: 14},
		{CountryCode: "FR", ConnectionName: "fr-par.prod.surfshark.com", Load: 45},
		{CountryCode: "NL", ConnectionName: "nl-ams.prod.surfshark.com", Load: 48},
	}
	picked := selectBenchmarkCandidates(all, SurfsharkBenchmarkRequest{
		CountryCodes: []string{"FR", "NL", "IT"},
		MaxServers:   3,
	})
	if len(picked) != 3 {
		t.Fatalf("expected 3 picked servers, got %d", len(picked))
	}
	got := map[string]bool{}
	for _, c := range picked {
		got[c.ConnectionName] = true
	}
	if !got["nl-ams.prod.surfshark.com"] || !got["fr-par.prod.surfshark.com"] {
		t.Fatalf("expected primary hubs nl-ams and fr-par to be selected, got %+v", picked)
	}
	if !got["it-rom.prod.surfshark.com"] {
		t.Fatalf("expected 1 IT fallback cluster to be selected, got %+v", picked)
	}
}

func TestResolveSurfsharkHostIPRejectsPoisonAndResolvesCleanIP(t *testing.T) {
	if _, ok := isCleanPublicIPv4("10.10.34.34"); ok {
		t.Fatalf("expected Iran poison IP 10.10.34.34 to be rejected")
	}
	if _, ok := isCleanPublicIPv4("198.18.0.1"); ok {
		t.Fatalf("expected FakeIP 198.18.0.1 to be rejected")
	}
	if _, ok := isCleanPublicIPv4("127.0.0.1"); ok {
		t.Fatalf("expected loopback 127.0.0.1 to be rejected")
	}
	if ip, ok := isCleanPublicIPv4("185.104.184.203"); !ok || ip != "185.104.184.203" {
		t.Fatalf("expected clean public IPv4 185.104.184.203 to be accepted, got %q (%v)", ip, ok)
	}

	origLookup := surfsharkDoHLookupFunc
	defer func() { surfsharkDoHLookupFunc = origLookup }()
	surfsharkDoHLookupFunc = func(_ context.Context, _ string) (string, error) {
		return "185.104.184.203", nil
	}

	priv, _, _ := wgutil.GenerateWireguardKeypair()
	creds, _ := ParseSurfsharkInput(priv, "tunneled")
	creds.ResolveDirectIP = true
	ob := BuildWireGuardOutbound(creds, SurfsharkCluster{
		ConnectionName: "de-fra.prod.surfshark.com",
		PubKey:         "pubDE==",
	}, "", 1360, 25, false)
	settings := ob["settings"].(map[string]any)
	peers := settings["peers"].([]map[string]any)
	if peers[0]["endpoint"] != "185.104.184.203:51820" {
		t.Fatalf("expected direct IP endpoint 185.104.184.203:51820, got %v", peers[0]["endpoint"])
	}
}

func TestParseSurfsharkConfPlaceholderKeyAndEmbeddedCatalog(t *testing.T) {
	placeholderConf := `#
[Interface]
Address = 10.14.0.2/16
PrivateKey = <insert_your_private_key_here>
DNS = 162.252.172.57, 149.154.159.92
[Peer]
PublicKey = sF/TlxU9XaDN3QQBT/lu2Pw9qpD3XpDqLBfInBtff2A=
AllowedIPs = 0.0.0.0/0
Endpoint = tr-ist.prod.surfshark.com:51820
`
	if _, err := ParseSurfsharkInput(placeholderConf, "tunneled"); err == nil {
		t.Fatalf("expected error when .conf has placeholder key and no fallback")
	}
	priv, pub, err := wgutil.GenerateWireguardKeypair()
	if err != nil {
		t.Fatalf("GenerateWireguardKeypair: %v", err)
	}
	creds, err := ParseSurfsharkInputWithFallback(placeholderConf, "tunneled", priv)
	if err != nil {
		t.Fatalf("expected fallback key parse to succeed: %v", err)
	}
	if creds.PublicKey != pub {
		t.Fatalf("expected public key %q, got %q", pub, creds.PublicKey)
	}
	if len(creds.ParsedPeers) != 1 || creds.ParsedPeers[0].ConnectionName != "tr-ist.prod.surfshark.com" || creds.ParsedPeers[0].CountryCode != "TR" {
		t.Fatalf("unexpected parsed peers: %+v", creds.ParsedPeers)
	}

	var embedded []SurfsharkCluster
	if err := json.Unmarshal(surfsharkEmbeddedClustersJSON, &embedded); err != nil {
		t.Fatalf("unmarshal embedded clusters: %v", err)
	}
	if len(embedded) < 100 {
		t.Fatalf("expected >= 100 embedded clusters, got %d", len(embedded))
	}
	hasTR, hasAL := false, false
	for _, c := range embedded {
		if c.CountryCode == "TR" {
			hasTR = true
		}
		if c.CountryCode == "AL" {
			hasAL = true
		}
	}
	if !hasTR || !hasAL {
		t.Fatalf("expected embedded catalog to include TR and AL")
	}
}

func TestSurfsharkMultiKeyPoolDistribution(t *testing.T) {
	priv1, pub1, err := wgutil.GenerateWireguardKeypair()
	if err != nil {
		t.Fatalf("GenerateWireguardKeypair 1: %v", err)
	}
	priv2, pub2, err := wgutil.GenerateWireguardKeypair()
	if err != nil {
		t.Fatalf("GenerateWireguardKeypair 2: %v", err)
	}
	creds := &SurfsharkCredentials{
		PrivateKey: priv1,
		PublicKey:  pub1,
		ExtraKeys: []SurfsharkKeyEntry{
			{Label: "DupPrimary", PrivateKey: priv1, PublicKey: pub1},
			{Label: "Key-2", PrivateKey: priv2, PublicKey: pub2},
		},
	}
	pool := creds.KeyPool()
	if len(pool) != 2 {
		t.Fatalf("expected 2 unique keys in pool, got %d", len(pool))
	}
	if creds.PrivateKeyForIndex(0) != priv1 || creds.PrivateKeyForIndex(1) != priv2 || creds.PrivateKeyForIndex(2) != priv1 {
		t.Fatalf("unexpected round-robin key distribution")
	}
	if !(SurfsharkAutoRotateConfig{}).adaptiveMTUEnabled() {
		t.Fatalf("expected adaptiveMTUEnabled to default to true")
	}
}

func TestSurfsharkKeyAuditDetectsOutboundAndInboundConflicts(t *testing.T) {
	priv1, pub1, err := wgutil.GenerateWireguardKeypair()
	if err != nil {
		t.Fatalf("GenerateWireguardKeypair 1: %v", err)
	}
	priv2, pub2, err := wgutil.GenerateWireguardKeypair()
	if err != nil {
		t.Fatalf("GenerateWireguardKeypair 2: %v", err)
	}
	creds := &SurfsharkCredentials{
		PrivateKey: priv1,
		PublicKey:  pub1,
		ExtraKeys: []SurfsharkKeyEntry{
			{Label: "Key-2", PrivateKey: priv2, PublicKey: pub2},
		},
	}

	conflictTpl := `{
		"outbounds": [
			{"tag": "surfshark-de-fra", "protocol": "wireguard", "settings": {"secretKey": "` + priv1 + `"}},
			{"tag": "surfshark-us-nyc", "protocol": "wireguard", "settings": {"secretKey": "` + priv1 + `"}}
		],
		"routing": {
			"rules": [
				{"type": "field", "inboundTag": ["inbound-de"], "outboundTag": "surfshark-de-fra"},
				{"type": "field", "inboundTag": ["inbound-us"], "outboundTag": "surfshark-us-nyc"}
			]
		}
	}`
	audit := AuditKeyUsage(creds, conflictTpl)
	if audit.TotalKeys != 2 {
		t.Fatalf("expected TotalKeys 2, got %d", audit.TotalKeys)
	}
	if len(audit.Conflicts) != 1 {
		t.Fatalf("expected 1 conflict, got %d: %+v", len(audit.Conflicts), audit.Conflicts)
	}
	if audit.Conflicts[0].Reason != "both" {
		t.Fatalf("expected conflict reason 'both', got %q", audit.Conflicts[0].Reason)
	}
	if len(audit.Conflicts[0].Outbounds) != 2 || len(audit.Conflicts[0].Inbounds) != 2 {
		t.Fatalf("expected 2 outbounds and 2 inbounds in conflict, got %+v", audit.Conflicts[0])
	}

	cleanTpl := `{
		"outbounds": [
			{"tag": "surfshark-de-fra", "protocol": "wireguard", "settings": {"secretKey": "` + priv1 + `"}},
			{"tag": "surfshark-us-nyc", "protocol": "wireguard", "settings": {"secretKey": "` + priv2 + `"}}
		],
		"routing": {
			"rules": [
				{"type": "field", "inboundTag": ["inbound-de"], "outboundTag": "surfshark-de-fra"},
				{"type": "field", "inboundTag": ["inbound-us"], "outboundTag": "surfshark-us-nyc"}
			]
		}
	}`
	cleanAudit := AuditKeyUsage(creds, cleanTpl)
	if len(cleanAudit.Conflicts) != 0 {
		t.Fatalf("expected 0 conflicts with unique keys, got %+v", cleanAudit.Conflicts)
	}
	if cleanAudit.AssignedKeys != 2 || cleanAudit.FreeKeys != 0 {
		t.Fatalf("expected 2 assigned / 0 free, got %d / %d", cleanAudit.AssignedKeys, cleanAudit.FreeKeys)
	}
}

func TestSurfsharkAllocateUniqueKeyAvoidsCollision(t *testing.T) {
	priv1, pub1, err := wgutil.GenerateWireguardKeypair()
	if err != nil {
		t.Fatalf("GenerateWireguardKeypair 1: %v", err)
	}
	priv2, pub2, err := wgutil.GenerateWireguardKeypair()
	if err != nil {
		t.Fatalf("GenerateWireguardKeypair 2: %v", err)
	}
	creds := &SurfsharkCredentials{
		PrivateKey: priv1,
		PublicKey:  pub1,
		ExtraKeys: []SurfsharkKeyEntry{
			{Label: "Key-2", PrivateKey: priv2, PublicKey: pub2},
		},
	}
	used := map[string]bool{}
	k1, r1 := AllocateUniqueKey(creds, used, "")
	if k1 != priv1 || r1 {
		t.Fatalf("expected first key priv1 with reused=false, got reused=%v", r1)
	}
	k2, r2 := AllocateUniqueKey(creds, used, priv1)
	if k2 != priv2 || r2 {
		t.Fatalf("expected second key priv2 with reused=false, got reused=%v", r2)
	}
	_, r3 := AllocateUniqueKey(creds, used, "")
	if !r3 {
		t.Fatalf("expected reused=true when key pool is exhausted")
	}
}

func TestSurfsharkEffectiveDefaultsAndMerging(t *testing.T) {
	cfg := SurfsharkAutoRotateConfig{TargetInboundID: 1, TargetInboundIDs: []int{1, 2, 3}}
	ids := cfg.effectiveTargetInboundIDs()
	if len(ids) != 3 || ids[0] != 1 || ids[1] != 2 || ids[2] != 3 {
		t.Fatalf("unexpected effectiveTargetInboundIDs: %v", ids)
	}
	minMs, maxMs, maxJ := cfg.effectivePingBounds()
	if minMs != 30 || maxMs != 190 || maxJ != 20 {
		t.Fatalf("unexpected default ping bounds: %d-%dms jitter<=%d", minMs, maxMs, maxJ)
	}
	req := SurfsharkPerUserRequest{BaseInboundID: 5, BaseInboundIDs: []int{5, 7}}
	rids := req.effectiveBaseInboundIDs()
	if len(rids) != 2 || rids[0] != 5 || rids[1] != 7 {
		t.Fatalf("unexpected effectiveBaseInboundIDs: %v", rids)
	}
}
