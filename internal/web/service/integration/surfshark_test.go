package integration

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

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
	ob := BuildWireGuardOutbound(creds, clusters[0], "", 1320, 25, true)
	if ob["tag"] != "surfshark-tr-ist" || ob["protocol"] != "wireguard" {
		t.Fatalf("unexpected outbound: %+v", ob)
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

func TestDialViaLoopbackSocks5(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		greet := make([]byte, 3)
		if _, err := io.ReadFull(conn, greet); err != nil {
			return
		}
		_, _ = conn.Write([]byte{0x05, 0x00})
		hdr := make([]byte, 4)
		if _, err := io.ReadFull(conn, hdr); err != nil {
			return
		}
		addrLen := 4
		if hdr[3] == 0x03 {
			b := make([]byte, 1)
			_, _ = io.ReadFull(conn, b)
			addrLen = int(b[0])
		}
		rest := make([]byte, addrLen+2)
		_, _ = io.ReadFull(conn, rest)
		time.Sleep(15 * time.Millisecond)
		_, _ = conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
	}()

	ms, err := dialViaLoopbackSocks5(ln.Addr().String(), "89.42.196.130", 2057, 2*time.Second)
	if err != nil {
		t.Fatalf("dialViaLoopbackSocks5 failed: %v", err)
	}
	if ms < 10 {
		t.Fatalf("expected >=10ms RTT from mock SOCKS5 server, got %dms", ms)
	}
}
