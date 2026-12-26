package integration

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/util/common"
	wgutil "github.com/mhsanaei/3x-ui/v3/internal/util/wireguard"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/outbound"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

const (
	surfsharkDefaultAddress = "10.14.0.2/32"
	surfsharkDefaultPort    = 51820
	surfsharkDefaultMTU     = 1320
	surfsharkDirectMTU      = 1400
	surfsharkHybridMTU      = 1340
	surfsharkCacheTTL       = 5 * time.Minute
	surfsharkMaxBench       = 150
	surfsharkDefaultBench   = 8
	surfsharkBenchChunkSize = 24
)

var (
	surfsharkDefaultDNS = []string{"162.252.172.57", "149.154.159.92"}
	surfsharkAPIBase    = "https://api.surfshark.com"
	surfsharkHTTPClient = &http.Client{Timeout: 15 * time.Second}
	surfsharkTagSanitRe = regexp.MustCompile(`[^a-z0-9-]+`)

	surfsharkCacheMu   sync.Mutex
	surfsharkCacheData []SurfsharkCluster
	surfsharkCacheAt   time.Time

	surfsharkBatchRunner = outbound.WithOutboundsBatchClients
)

// SurfsharkService manages Surfshark WireGuard credentials, live cluster catalog,
// multi-packet/MTU benchmarking, and per-user multi-country smart routing.
type SurfsharkService struct {
	service.SettingService
}

// SurfsharkCredentials holds the stored Surfshark WireGuard identity and mode.
type SurfsharkCredentials struct {
	PrivateKey         string   `json:"privateKey"`
	PublicKey          string   `json:"publicKey"`
	Address            string   `json:"address"`
	DNS                []string `json:"dns"`
	ConnectionMode     string   `json:"connectionMode"` // tunneled | direct | hybrid
	IranServerAddr     string   `json:"iranServerAddr,omitempty"`
	RecommendedMTU     int      `json:"recommendedMtu"`
	KernelTunSupported bool     `json:"kernelTunSupported"`
	HasKey             bool     `json:"hasKey"`
	UpdatedAt          int64    `json:"updatedAt"`
}

// SurfsharkCluster represents a single WireGuard cluster from Surfshark's public API.
type SurfsharkCluster struct {
	ID             string   `json:"id"`
	Country        string   `json:"country"`
	CountryCode    string   `json:"countryCode"`
	Region         string   `json:"region"`
	RegionCode     string   `json:"regionCode"`
	Location       string   `json:"location"`
	ConnectionName string   `json:"connectionName"`
	Endpoint       string   `json:"endpoint"`
	PubKey         string   `json:"pubKey"`
	Load           int      `json:"load"`
	Tags           []string `json:"tags"`
	FlagURL        string   `json:"flagUrl,omitempty"`
}

// SurfsharkBenchmarkRequest defines candidate servers and MTU options to benchmark.
type SurfsharkBenchmarkRequest struct {
	ConnectionNames  []string `json:"connectionNames"`
	CountryCodes     []string `json:"countryCodes"`
	IranServerAddr   string   `json:"iranServerAddr"`
	ScanAllCountries bool     `json:"scanAllCountries"`
	SkipMTUSweep     bool     `json:"skipMtuSweep"`
	MaxServers       int      `json:"maxServers"`
	MTUs             []int    `json:"mtus"`
	ConnectionMode   string   `json:"connectionMode"` // tunneled | direct | hybrid
}

// SurfsharkServerBenchResult stores multi-packet probe outcomes for one cluster.
type SurfsharkServerBenchResult struct {
	ConnectionName  string  `json:"connectionName"`
	Country         string  `json:"country"`
	CountryCode     string  `json:"countryCode"`
	Location        string  `json:"location"`
	PubKey          string  `json:"pubKey"`
	Load            int     `json:"load"`
	MTU             int     `json:"mtu"`
	Success         bool    `json:"success"`
	PingMs          int64   `json:"pingMs"`
	IranPingMs      int64   `json:"iranPingMs,omitempty"`
	JitterMs        int64   `json:"jitterMs"`
	Packet4KMs      int64   `json:"packet4kMs"`
	Packet64KMs     int64   `json:"packet64kMs"`
	FragmentationOK bool    `json:"fragmentationOk"`
	DownloadMbps    float64 `json:"downloadMbps"`
	Score           float64 `json:"score"`
	Error           string  `json:"error,omitempty"`
}

// SurfsharkMTUBenchResult stores packet health and speed for one MTU value.
type SurfsharkMTUBenchResult struct {
	MTU             int     `json:"mtu"`
	Success         bool    `json:"success"`
	PingMs          int64   `json:"pingMs"`
	Packet64KMs     int64   `json:"packet64kMs"`
	FragmentationOK bool    `json:"fragmentationOk"`
	DownloadMbps    float64 `json:"downloadMbps"`
	Score           float64 `json:"score"`
	Recommended     bool    `json:"recommended"`
	Error           string  `json:"error,omitempty"`
}

// SurfsharkBenchmarkResponse returns ranked server and MTU benchmark findings.
type SurfsharkBenchmarkResponse struct {
	BestServer     *SurfsharkServerBenchResult  `json:"bestServer,omitempty"`
	RecommendedMTU int                          `json:"recommendedMtu"`
	ConnectionMode string                       `json:"connectionMode"`
	KernelTunReady bool                         `json:"kernelTunReady"`
	ServerResults  []SurfsharkServerBenchResult `json:"serverResults"`
	MTUResults     []SurfsharkMTUBenchResult    `json:"mtuResults"`
	TestedAt       int64                        `json:"testedAt"`
}

// SurfsharkCountryTarget maps one country outbound to an existing or cloned inbound.
type SurfsharkCountryTarget struct {
	OutboundTag string `json:"outboundTag"`
	CountryCode string `json:"countryCode"`
	Country     string `json:"country"`
	InboundID   int    `json:"inboundId,omitempty"`
}

// SurfsharkPerUserRequest configures per-user/device smart country auto-selection.
type SurfsharkPerUserRequest struct {
	Mode              string                   `json:"mode"` // clone | bind
	BaseInboundID     int                      `json:"baseInboundId"`
	Countries         []SurfsharkCountryTarget `json:"countries"`
	Outbounds         []map[string]any         `json:"outbounds,omitempty"`
	CreateSubBalancer bool                     `json:"createSubBalancer"`
	BalancerRemark    string                   `json:"balancerRemark"`
}

// SurfsharkPerUserResult summarizes created/bound inbounds, routing rules, and SubBalancer.
type SurfsharkPerUserResult struct {
	InboundIDs      []int    `json:"inboundIds"`
	InboundTags     []string `json:"inboundTags"`
	RoutingRulesAdd int      `json:"routingRulesAdded"`
	SubBalancerID   int      `json:"subBalancerId,omitempty"`
	SubBalancerName string   `json:"subBalancerName,omitempty"`
}

func defaultMTUForMode(mode string) int {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "direct":
		return surfsharkDirectMTU
	case "hybrid":
		return surfsharkHybridMTU
	default:
		return surfsharkDefaultMTU
	}
}

func normalizeConnectionMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "direct":
		return "direct"
	case "hybrid":
		return "hybrid"
	default:
		return "tunneled"
	}
}

func normalizeSurfsharkAddress(addr string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return surfsharkDefaultAddress
	}
	first, _, _ := strings.Cut(addr, ",")
	first = strings.TrimSpace(first)
	if first == "" {
		return surfsharkDefaultAddress
	}
	if !strings.Contains(first, "/") {
		return first + "/32"
	}
	return first
}

// ParseSurfsharkInput accepts either a full WireGuard .conf file or a raw base64 PrivateKey.
func ParseSurfsharkInput(input string, mode string) (*SurfsharkCredentials, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return nil, common.NewError("Surfshark WireGuard private key or .conf content is required")
	}
	mode = normalizeConnectionMode(mode)
	creds := &SurfsharkCredentials{
		Address:            surfsharkDefaultAddress,
		DNS:                slices.Clone(surfsharkDefaultDNS),
		ConnectionMode:     mode,
		RecommendedMTU:     defaultMTUForMode(mode),
		KernelTunSupported: !xray.KernelTunBlocked(),
		UpdatedAt:          time.Now().Unix(),
	}

	if strings.Contains(trimmed, "[Interface]") || strings.Contains(trimmed, "PrivateKey") {
		for line := range strings.SplitSeq(trimmed, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "[") {
				continue
			}
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			key := strings.ToLower(strings.TrimSpace(k))
			val := strings.TrimSpace(v)
			switch key {
			case "privatekey":
				creds.PrivateKey = val
			case "address":
				creds.Address = normalizeSurfsharkAddress(val)
			case "dns":
				var dns []string
				for part := range strings.SplitSeq(val, ",") {
					p := strings.TrimSpace(part)
					if p != "" {
						dns = append(dns, p)
					}
				}
				if len(dns) > 0 {
					creds.DNS = dns
				}
			case "mtu":
				if m, err := strconv.Atoi(val); err == nil && m >= 1200 && m <= 1500 {
					creds.RecommendedMTU = m
				}
			}
		}
	} else {
		creds.PrivateKey = trimmed
	}

	pub, err := wgutil.PublicKeyFromPrivate(creds.PrivateKey)
	if err != nil {
		return nil, common.NewErrorf("invalid WireGuard private key: %v", err)
	}
	creds.PublicKey = pub
	creds.HasKey = true
	return creds, nil
}

// ParseAndSaveCredentials parses, validates, and persists Surfshark credentials.
func (s *SurfsharkService) ParseAndSaveCredentials(input string, mode string) (*SurfsharkCredentials, error) {
	creds, err := ParseSurfsharkInput(input, mode)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(creds)
	if err != nil {
		return nil, err
	}
	if err := s.SetSurfshark(string(raw)); err != nil {
		return nil, err
	}
	return creds, nil
}

// GetData returns the stored Surfshark credentials and live host kernel TUN capability.
func (s *SurfsharkService) GetData() (*SurfsharkCredentials, error) {
	raw, err := s.GetSurfshark()
	if err != nil {
		return nil, err
	}
	creds := &SurfsharkCredentials{
		Address:            surfsharkDefaultAddress,
		DNS:                slices.Clone(surfsharkDefaultDNS),
		ConnectionMode:     "tunneled",
		RecommendedMTU:     surfsharkDefaultMTU,
		KernelTunSupported: !xray.KernelTunBlocked(),
	}
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), creds); err == nil {
			creds.HasKey = strings.TrimSpace(creds.PrivateKey) != ""
			creds.ConnectionMode = normalizeConnectionMode(creds.ConnectionMode)
			if creds.RecommendedMTU < 1200 || creds.RecommendedMTU > 1500 {
				creds.RecommendedMTU = defaultMTUForMode(creds.ConnectionMode)
			}
			if len(creds.DNS) == 0 {
				creds.DNS = slices.Clone(surfsharkDefaultDNS)
			}
			creds.Address = normalizeSurfsharkAddress(creds.Address)
		}
	}
	creds.KernelTunSupported = !xray.KernelTunBlocked()
	return creds, nil
}

// DeleteData clears stored Surfshark credentials.
func (s *SurfsharkService) DeleteData() error {
	return s.SetSurfshark("")
}

// GetClusters fetches Surfshark's live WireGuard cluster list (cached for 5 minutes).
func (s *SurfsharkService) GetClusters(forceRefresh bool) ([]SurfsharkCluster, error) {
	surfsharkCacheMu.Lock()
	if !forceRefresh && len(surfsharkCacheData) > 0 && time.Since(surfsharkCacheAt) < surfsharkCacheTTL {
		out := slices.Clone(surfsharkCacheData)
		surfsharkCacheMu.Unlock()
		return out, nil
	}
	surfsharkCacheMu.Unlock()

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, surfsharkAPIBase+"/v4/server/clusters/generic", nil)
	if err != nil {
		return nil, err
	}
	resp, err := surfsharkHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, common.NewErrorf("Surfshark API error: %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize))
	if err != nil {
		return nil, err
	}

	var raw []struct {
		ID             string   `json:"id"`
		Country        string   `json:"country"`
		CountryCode    string   `json:"countryCode"`
		Region         string   `json:"region"`
		RegionCode     string   `json:"regionCode"`
		Location       string   `json:"location"`
		ConnectionName string   `json:"connectionName"`
		PubKey         string   `json:"pubKey"`
		Load           int      `json:"load"`
		Tags           []string `json:"tags"`
		FlagURL        string   `json:"flagUrl"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}

	clusters := make([]SurfsharkCluster, 0, len(raw))
	for _, r := range raw {
		if strings.TrimSpace(r.ConnectionName) == "" || strings.TrimSpace(r.PubKey) == "" {
			continue
		}
		clusters = append(clusters, SurfsharkCluster{
			ID:             r.ID,
			Country:        r.Country,
			CountryCode:    strings.ToUpper(r.CountryCode),
			Region:         r.Region,
			RegionCode:     r.RegionCode,
			Location:       r.Location,
			ConnectionName: r.ConnectionName,
			Endpoint:       fmt.Sprintf("%s:%d", r.ConnectionName, surfsharkDefaultPort),
			PubKey:         r.PubKey,
			Load:           r.Load,
			Tags:           r.Tags,
			FlagURL:        r.FlagURL,
		})
	}
	sort.Slice(clusters, func(i, j int) bool {
		if clusters[i].Load != clusters[j].Load {
			return clusters[i].Load < clusters[j].Load
		}
		return clusters[i].Country < clusters[j].Country
	})

	surfsharkCacheMu.Lock()
	surfsharkCacheData = slices.Clone(clusters)
	surfsharkCacheAt = time.Now()
	surfsharkCacheMu.Unlock()
	return clusters, nil
}

// SanitizeSurfsharkTag generates a stable lowercase outbound tag for a cluster.
func SanitizeSurfsharkTag(connectionName string) string {
	prefix, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(connectionName)), ".")
	tag := surfsharkTagSanitRe.ReplaceAllString("surfshark-"+prefix, "-")
	tag = strings.Trim(tag, "-")
	if tag == "" {
		return "surfshark-wg"
	}
	return tag
}

// BuildWireGuardOutbound builds an Xray WireGuard outbound JSON object matching panel schemas.
func BuildWireGuardOutbound(creds *SurfsharkCredentials, cluster SurfsharkCluster, customTag string, mtu int, keepAlive int, useKernelTun bool) map[string]any {
	tag := strings.TrimSpace(customTag)
	if tag == "" {
		tag = SanitizeSurfsharkTag(cluster.ConnectionName)
	}
	if mtu < 1200 || mtu > 1500 {
		mtu = defaultMTUForMode(creds.ConnectionMode)
	}
	if keepAlive < 0 {
		keepAlive = 25
	}
	noKernelTun := true
	if useKernelTun && !xray.KernelTunBlocked() {
		noKernelTun = false
	}
	return map[string]any{
		"tag":      tag,
		"protocol": "wireguard",
		"settings": map[string]any{
			"secretKey":   creds.PrivateKey,
			"address":     []string{normalizeSurfsharkAddress(creds.Address)},
			"mtu":         mtu,
			"noKernelTun": noKernelTun,
			"peers": []map[string]any{
				{
					"endpoint":   fmt.Sprintf("%s:%d", cluster.ConnectionName, surfsharkDefaultPort),
					"publicKey":  cluster.PubKey,
					"allowedIPs": []string{"0.0.0.0/0"},
					"keepAlive":  keepAlive,
				},
			},
		},
	}
}

func selectBenchmarkCandidates(all []SurfsharkCluster, req SurfsharkBenchmarkRequest) []SurfsharkCluster {
	maxN := req.MaxServers
	if maxN <= 0 {
		maxN = surfsharkDefaultBench
	}
	if maxN > surfsharkMaxBench {
		maxN = surfsharkMaxBench
	}

	if req.ScanAllCountries {
		seen := make(map[string]bool)
		var picked []SurfsharkCluster
		for _, c := range all {
			if c.CountryCode == "" || seen[c.CountryCode] {
				continue
			}
			seen[c.CountryCode] = true
			picked = append(picked, c)
			if len(picked) >= maxN {
				break
			}
		}
		if len(picked) > 0 {
			return picked
		}
	}

	if len(req.ConnectionNames) > 0 {
		want := make(map[string]bool, len(req.ConnectionNames))
		for _, cn := range req.ConnectionNames {
			want[strings.ToLower(strings.TrimSpace(cn))] = true
		}
		var picked []SurfsharkCluster
		for _, c := range all {
			if want[strings.ToLower(c.ConnectionName)] {
				picked = append(picked, c)
				if len(picked) >= maxN {
					break
				}
			}
		}
		if len(picked) > 0 {
			return picked
		}
	}

	if len(req.CountryCodes) > 0 {
		want := make(map[string]bool, len(req.CountryCodes))
		for _, cc := range req.CountryCodes {
			want[strings.ToUpper(strings.TrimSpace(cc))] = true
		}
		var picked []SurfsharkCluster
		for _, c := range all {
			if want[strings.ToUpper(c.CountryCode)] {
				picked = append(picked, c)
				if len(picked) >= maxN {
					break
				}
			}
		}
		if len(picked) > 0 {
			return picked
		}
	}

	preferred := []string{"TR", "BG", "DE", "NL", "FI", "GB", "AE", "FR", "SE", "AT"}
	prefSet := make(map[string]bool, len(preferred))
	for _, cc := range preferred {
		prefSet[cc] = true
	}
	seenCountry := make(map[string]bool)
	var picked []SurfsharkCluster
	for _, c := range all {
		if prefSet[c.CountryCode] && !seenCountry[c.CountryCode] {
			seenCountry[c.CountryCode] = true
			picked = append(picked, c)
			if len(picked) >= maxN {
				return picked
			}
		}
	}
	for _, c := range all {
		if len(picked) >= maxN {
			break
		}
		if !seenCountry[c.CountryCode] {
			seenCountry[c.CountryCode] = true
			picked = append(picked, c)
		}
	}
	return picked
}

func computeServerScore(r SurfsharkServerBenchResult, hasIranTarget bool) float64 {
	if !r.Success {
		return 0
	}
	score := 35.0
	if hasIranTarget {
		if r.IranPingMs > 0 {
			score += math.Max(0, 35.0-float64(r.IranPingMs)/12.0)
		} else {
			score -= 15.0
		}
		if r.DownloadMbps > 0 {
			score += math.Min(20.0, r.DownloadMbps*0.25)
		}
		if r.PingMs > 0 {
			score += math.Max(0, 10.0-float64(r.PingMs)/30.0)
		}
	} else {
		if r.DownloadMbps > 0 {
			score += math.Min(35.0, r.DownloadMbps*0.45)
		}
		if r.PingMs > 0 {
			score += math.Max(0, 15.0-float64(r.PingMs)/25.0)
		}
	}
	if r.FragmentationOK {
		score += 5.0
	}
	if r.Load > 0 {
		score += math.Max(0, 5.0-float64(r.Load)/20.0)
	}
	if r.JitterMs > 60 {
		score -= math.Min(8.0, float64(r.JitterMs-60)/15.0)
	}
	if score < 0 {
		return 0
	}
	if score > 100 {
		return 100
	}
	return math.Round(score*10) / 10
}

func isPrivateIranHost(host string) bool {
	ip := net.ParseIP(host)
	if ip == nil {
		return strings.EqualFold(host, "localhost")
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()
}

func normalizeIranTarget(raw string) (host string, port string) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "http://")
	if idx := strings.IndexByte(s, '/'); idx >= 0 {
		s = s[:idx]
	}
	if h, p, err := net.SplitHostPort(s); err == nil {
		return strings.TrimSpace(h), strings.TrimSpace(p)
	}
	return strings.Trim(strings.TrimSpace(s), "[]"), ""
}

// measureIranRTT measures real upstream round-trip latency through the Surfshark
// SOCKS5 proxy client to the user's Iran server IP/host.
func measureIranRTT(client *http.Client, iranAddr string) int64 {
	host, port := normalizeIranTarget(iranAddr)
	if host == "" || isPrivateIranHost(host) {
		return 0
	}
	baseTr, ok := client.Transport.(*http.Transport)
	if !ok || baseTr == nil {
		return 0
	}
	clonedTr := baseTr.Clone()
	clonedTr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	probeClient := &http.Client{
		Transport: clonedTr,
		Timeout:   3500 * time.Millisecond,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	defer clonedTr.CloseIdleConnections()

	var urls []string
	if port != "" {
		urls = []string{
			fmt.Sprintf("https://%s:%s/", host, port),
			fmt.Sprintf("http://%s:%s/", host, port),
		}
	} else {
		urls = []string{
			fmt.Sprintf("https://%s:443/", host),
			fmt.Sprintf("http://%s:80/", host),
		}
	}
	for _, u := range urls {
		ctx, cancel := context.WithTimeout(context.Background(), 3500*time.Millisecond)
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, u, nil)
		if err != nil {
			cancel()
			continue
		}
		start := time.Now()
		resp, err := probeClient.Do(req)
		elapsed := max(time.Since(start).Milliseconds(), 1)
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		cancel()
		if err == nil {
			return elapsed
		}
	}
	return 0
}

func computeMTUScore(r SurfsharkMTUBenchResult, mode string) float64 {
	if !r.Success {
		return 0
	}
	score := 40.0
	if r.DownloadMbps > 0 {
		score += math.Min(40.0, r.DownloadMbps*0.5)
	}
	if r.PingMs > 0 {
		score += math.Max(0, 10.0-float64(r.PingMs)/35.0)
	}
	if r.FragmentationOK {
		score += 10.0
	} else {
		score -= 25.0
	}
	// Avoid double-encapsulation fragmentation for Iran-tunneled nginx-pro setups.
	if mode == "tunneled" && r.MTU >= 1380 {
		score -= 6.0
	}
	if mode == "tunneled" && r.MTU >= 1280 && r.MTU <= 1340 && r.FragmentationOK {
		score += 3.0
	}
	if score < 0 {
		return 0
	}
	if score > 100 {
		return 100
	}
	return math.Round(score*10) / 10
}

func probeGetBytes(client *http.Client, targetURL string, timeout time.Duration) (int64, int64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return 0, 0, err
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return 0, time.Since(start).Milliseconds(), fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	n, err := io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<20))
	elapsedMs := max(time.Since(start).Milliseconds(), 1)
	if err != nil && n == 0 {
		return 0, elapsedMs, err
	}
	return n, elapsedMs, nil
}

func measureMultiPacket(client *http.Client) (pingMs, jitterMs, p4kMs, p64kMs int64, fragOK bool, mbps float64, err error) {
	// 1. Small Packet (64B / HTTP 204) x 2 samples for warm RTT + jitter
	var samples []int64
	for range 2 {
		_, ms, e := probeGetBytes(client, "https://www.google.com/generate_204", 4*time.Second)
		if e == nil {
			samples = append(samples, ms)
		}
	}
	if len(samples) == 0 {
		return 0, 0, 0, 0, false, 0, errors.New("small packet (64B) probe failed")
	}
	minPing, maxPing := samples[0], samples[0]
	var sum int64
	for _, s := range samples {
		sum += s
		if s < minPing {
			minPing = s
		}
		if s > maxPing {
			maxPing = s
		}
	}
	pingMs = sum / int64(len(samples))
	jitterMs = maxPing - minPing

	// 2. Medium Packet (4KB)
	if _, ms, e := probeGetBytes(client, "https://speed.cloudflare.com/__down?bytes=4096", 4*time.Second); e == nil {
		p4kMs = ms
	}

	// 3. Large Packet / MTU Boundary (64KB)
	if n, ms, e := probeGetBytes(client, "https://speed.cloudflare.com/__down?bytes=65536", 5*time.Second); e == nil && n >= 32768 {
		p64kMs = ms
		fragOK = true
	}

	// 4. Throughput stream (1.5MB)
	if n, ms, e := probeGetBytes(client, "https://speed.cloudflare.com/__down?bytes=1500000", 6*time.Second); e == nil && n > 0 && ms > 0 {
		bits := float64(n) * 8.0
		sec := float64(ms) / 1000.0
		mbps = math.Round((bits/sec/1_000_000.0)*100) / 100
	}
	return pingMs, jitterMs, p4kMs, p64kMs, fragOK, mbps, nil
}

// RunBenchmark executes a 2-stage benchmark:
// Stage A races candidate clusters with multi-packet probes (64B, 4KB, 64KB, 1.5MB).
// Stage B sweeps multiple MTUs on the top cluster to determine the anti-fragmentation optimum.
func (s *SurfsharkService) RunBenchmark(req SurfsharkBenchmarkRequest) (*SurfsharkBenchmarkResponse, error) {
	creds, err := s.GetData()
	if err != nil {
		return nil, err
	}
	if !creds.HasKey {
		return nil, common.NewError("Please save your Surfshark WireGuard PrivateKey or .conf first")
	}
	mode := normalizeConnectionMode(req.ConnectionMode)
	if req.ConnectionMode == "" {
		mode = creds.ConnectionMode
	}
	iranAddr := strings.TrimSpace(req.IranServerAddr)
	if iranAddr == "" {
		iranAddr = strings.TrimSpace(creds.IranServerAddr)
	} else if iranAddr != creds.IranServerAddr {
		creds.IranServerAddr = iranAddr
		if raw, mErr := json.Marshal(creds); mErr == nil {
			_ = s.SetSurfshark(string(raw))
		}
	}
	hasIranTarget := iranAddr != ""

	clusters, err := s.GetClusters(false)
	if err != nil {
		return nil, err
	}
	if req.ScanAllCountries && req.MaxServers <= 0 {
		req.MaxServers = surfsharkMaxBench
	}
	candidates := selectBenchmarkCandidates(clusters, req)
	if len(candidates) == 0 {
		return nil, common.NewError("No matching Surfshark clusters found to benchmark")
	}

	baseMTU := defaultMTUForMode(mode)
	serverResults := make([]SurfsharkServerBenchResult, len(candidates))

	// Run in chunks of surfsharkBenchChunkSize so large/all-country sweeps never overload one Xray process.
	fastOnly := len(candidates) > 12
	for start := 0; start < len(candidates); start += surfsharkBenchChunkSize {
		end := min(start+surfsharkBenchChunkSize, len(candidates))
		chunk := candidates[start:end]
		outbounds := make([]map[string]any, 0, len(chunk))
		for i, c := range chunk {
			outbounds = append(outbounds, BuildWireGuardOutbound(creds, c, fmt.Sprintf("ss-bench-%d", start+i), baseMTU, 25, false))
		}
		err = surfsharkBatchRunner(outbounds, nil, nil, 7*time.Second, func(clients map[string]*http.Client) error {
			var wg sync.WaitGroup
			for i, c := range chunk {
				idx := start + i
				tag := fmt.Sprintf("ss-bench-%d", idx)
				wg.Add(1)
				go func(resultIdx int, t string, cl SurfsharkCluster) {
					defer wg.Done()
					res := SurfsharkServerBenchResult{
						ConnectionName: cl.ConnectionName,
						Country:        cl.Country,
						CountryCode:    cl.CountryCode,
						Location:       cl.Location,
						PubKey:         cl.PubKey,
						Load:           cl.Load,
						MTU:            baseMTU,
					}
					client := clients[t]
					if client == nil {
						res.Error = "probe client unavailable"
						serverResults[resultIdx] = res
						return
					}
					if fastOnly {
						_, ms, e := probeGetBytes(client, "https://www.google.com/generate_204", 3500*time.Millisecond)
						if e != nil {
							res.Error = e.Error()
						} else {
							res.Success = true
							res.PingMs = ms
							if hasIranTarget {
								res.IranPingMs = measureIranRTT(client, iranAddr)
							}
							res.Score = computeServerScore(res, hasIranTarget)
						}
					} else {
						ping, jitter, p4k, p64k, fragOK, mbps, e := measureMultiPacket(client)
						if e != nil {
							res.Error = e.Error()
						} else {
							res.Success = true
							res.PingMs = ping
							res.JitterMs = jitter
							res.Packet4KMs = p4k
							res.Packet64KMs = p64k
							res.FragmentationOK = fragOK
							res.DownloadMbps = mbps
							if hasIranTarget {
								res.IranPingMs = measureIranRTT(client, iranAddr)
							}
							res.Score = computeServerScore(res, hasIranTarget)
						}
					}
					serverResults[resultIdx] = res
				}(idx, tag, c)
			}
			wg.Wait()
			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	sort.Slice(serverResults, func(i, j int) bool {
		if serverResults[i].Success != serverResults[j].Success {
			return serverResults[i].Success
		}
		if serverResults[i].Score != serverResults[j].Score {
			return serverResults[i].Score > serverResults[j].Score
		}
		return serverResults[i].PingMs < serverResults[j].PingMs
	})

	// Phase 2 for large/all-country sweeps: run deep multi-packet + Mbps speed test on Top 12 winners.
	if fastOnly {
		topCount := 0
		for i := range serverResults {
			if serverResults[i].Success && topCount < 12 {
				topCount++
			}
		}
		if topCount > 0 {
			topObs := make([]map[string]any, 0, topCount)
			for i := range topCount {
				sr := serverResults[i]
				cl := SurfsharkCluster{
					ConnectionName: sr.ConnectionName,
					Country:        sr.Country,
					CountryCode:    sr.CountryCode,
					Location:       sr.Location,
					PubKey:         sr.PubKey,
					Load:           sr.Load,
				}
				topObs = append(topObs, BuildWireGuardOutbound(creds, cl, fmt.Sprintf("ss-deep-%d", i), baseMTU, 25, false))
			}
			_ = surfsharkBatchRunner(topObs, nil, nil, 8*time.Second, func(clients map[string]*http.Client) error {
				var wg sync.WaitGroup
				for i := range topCount {
					tag := fmt.Sprintf("ss-deep-%d", i)
					wg.Add(1)
					go func(idx int, t string) {
						defer wg.Done()
						client := clients[t]
						if client == nil {
							return
						}
						ping, jitter, p4k, p64k, fragOK, mbps, e := measureMultiPacket(client)
						if e == nil {
							serverResults[idx].PingMs = ping
							serverResults[idx].JitterMs = jitter
							serverResults[idx].Packet4KMs = p4k
							serverResults[idx].Packet64KMs = p64k
							serverResults[idx].FragmentationOK = fragOK
							serverResults[idx].DownloadMbps = mbps
							serverResults[idx].Score = computeServerScore(serverResults[idx], hasIranTarget)
						}
					}(i, tag)
				}
				wg.Wait()
				return nil
			})
			sort.Slice(serverResults, func(i, j int) bool {
				if serverResults[i].Success != serverResults[j].Success {
					return serverResults[i].Success
				}
				if serverResults[i].Score != serverResults[j].Score {
					return serverResults[i].Score > serverResults[j].Score
				}
				return serverResults[i].PingMs < serverResults[j].PingMs
			})
		}
	}

	resp := &SurfsharkBenchmarkResponse{
		ConnectionMode: mode,
		RecommendedMTU: baseMTU,
		KernelTunReady: !xray.KernelTunBlocked(),
		ServerResults:  serverResults,
		MTUResults:     []SurfsharkMTUBenchResult{},
		TestedAt:       time.Now().Unix(),
	}
	if len(serverResults) == 0 || !serverResults[0].Success {
		return resp, nil
	}

	best := serverResults[0]
	resp.BestServer = &best

	// Stage B: MTU sweep on winning server.
	mtus := req.MTUs
	if len(mtus) == 0 {
		mtus = []int{1280, 1320, 1340, 1380, 1420}
	}
	bestCluster := SurfsharkCluster{
		ConnectionName: best.ConnectionName,
		Country:        best.Country,
		CountryCode:    best.CountryCode,
		Location:       best.Location,
		PubKey:         best.PubKey,
		Load:           best.Load,
	}
	mtuObs := make([]map[string]any, 0, len(mtus))
	for _, m := range mtus {
		if m < 1200 || m > 1500 {
			continue
		}
		mtuObs = append(mtuObs, BuildWireGuardOutbound(creds, bestCluster, fmt.Sprintf("ss-mtu-%d", m), m, 25, false))
	}
	mtuResults := make([]SurfsharkMTUBenchResult, len(mtuObs))
	_ = surfsharkBatchRunner(mtuObs, nil, nil, 8*time.Second, func(clients map[string]*http.Client) error {
		var wg sync.WaitGroup
		for i, ob := range mtuObs {
			tag, _ := ob["tag"].(string)
			m := mtus[i]
			wg.Add(1)
			go func(idx int, t string, mtuVal int) {
				defer wg.Done()
				mr := SurfsharkMTUBenchResult{MTU: mtuVal}
				client := clients[t]
				if client == nil {
					mr.Error = "probe client unavailable"
					mtuResults[idx] = mr
					return
				}
				ping, _, _, p64k, fragOK, mbps, e := measureMultiPacket(client)
				if e != nil {
					mr.Error = e.Error()
				} else {
					mr.Success = true
					mr.PingMs = ping
					mr.Packet64KMs = p64k
					mr.FragmentationOK = fragOK
					mr.DownloadMbps = mbps
					mr.Score = computeMTUScore(mr, mode)
				}
				mtuResults[idx] = mr
			}(i, tag, m)
		}
		wg.Wait()
		return nil
	})

	bestMTUIdx := -1
	for i := range mtuResults {
		if mtuResults[i].Success && (bestMTUIdx == -1 || mtuResults[i].Score > mtuResults[bestMTUIdx].Score) {
			bestMTUIdx = i
		}
	}
	if bestMTUIdx >= 0 {
		mtuResults[bestMTUIdx].Recommended = true
		resp.RecommendedMTU = mtuResults[bestMTUIdx].MTU
	}
	resp.MTUResults = mtuResults
	return resp, nil
}

// SetupPerUserSmartRouting provisions per-country inbound routes (clone or bind)
// plus a client-side leastPing SubBalancer so each user's device automatically
// connects through whichever Surfshark country has the lowest real ping on their ISP.
func (s *SurfsharkService) SetupPerUserSmartRouting(req SurfsharkPerUserRequest) (*SurfsharkPerUserResult, error) {
	if len(req.Countries) == 0 {
		return nil, common.NewError("at least one country outbound target is required")
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "clone"
	}

	db := database.GetDB()
	inboundIDs := make([]int, 0, len(req.Countries))
	inboundTags := make([]string, 0, len(req.Countries))
	routes := make([]map[string]any, 0, len(req.Countries))

	if mode == "bind" {
		for _, tgt := range req.Countries {
			if tgt.InboundID <= 0 || strings.TrimSpace(tgt.OutboundTag) == "" {
				return nil, common.NewError("each bound country target requires inboundId and outboundTag")
			}
			var ib model.Inbound
			if err := db.First(&ib, tgt.InboundID).Error; err != nil {
				return nil, common.NewErrorf("inbound %d not found: %v", tgt.InboundID, err)
			}
			inboundIDs = append(inboundIDs, ib.Id)
			inboundTags = append(inboundTags, ib.Tag)
			routes = append(routes, map[string]any{
				"type":        "field",
				"inboundTag":  []string{ib.Tag},
				"outboundTag": strings.TrimSpace(tgt.OutboundTag),
			})
		}
	} else {
		if req.BaseInboundID <= 0 {
			return nil, common.NewError("baseInboundId is required in clone mode")
		}
		var base model.Inbound
		if err := db.First(&base, req.BaseInboundID).Error; err != nil {
			return nil, common.NewErrorf("base inbound %d not found: %v", req.BaseInboundID, err)
		}
		usedPorts := map[int]bool{}
		var allPorts []int
		db.Model(&model.Inbound{}).Pluck("port", &allPorts)
		for _, p := range allPorts {
			usedPorts[p] = true
		}
		nextPort := base.Port + 1
		if nextPort < 10000 {
			nextPort = 20000
		}
		for _, tgt := range req.Countries {
			outTag := strings.TrimSpace(tgt.OutboundTag)
			if outTag == "" {
				continue
			}
			for nextPort < 65000 {
				if !usedPorts[nextPort] {
					if ln, lnErr := net.Listen("tcp", fmt.Sprintf(":%d", nextPort)); lnErr == nil {
						_ = ln.Close()
						break
					}
				}
				nextPort++
			}
			usedPorts[nextPort] = true

			label := strings.TrimSpace(tgt.Country)
			if label == "" {
				label = strings.ToUpper(strings.TrimSpace(tgt.CountryCode))
			}
			if label == "" {
				label = outTag
			}
			clone := base
			clone.Id = 0
			clone.Up = 0
			clone.Down = 0
			clone.Port = nextPort
			clone.Tag = fmt.Sprintf("inbound-%d-%s", nextPort, surfsharkTagSanitRe.ReplaceAllString(strings.ToLower(tgt.CountryCode), ""))
			clone.Remark = fmt.Sprintf("%s (%s)", base.Remark, label)
			if strings.TrimSpace(base.Remark) == "" {
				clone.Remark = fmt.Sprintf("Surfshark %s", label)
			}
			clone.ClientStats = nil
			if err := db.Create(&clone).Error; err != nil {
				return nil, err
			}
			// Copy client_inbounds mappings so Xray loads all existing clients on the cloned inbound immediately.
			var baseLinks []model.ClientInbound
			if err := db.Where("inbound_id = ?", base.Id).Find(&baseLinks).Error; err == nil && len(baseLinks) > 0 {
				clonedLinks := make([]model.ClientInbound, 0, len(baseLinks))
				for _, link := range baseLinks {
					clonedLinks = append(clonedLinks, model.ClientInbound{
						ClientId:     link.ClientId,
						InboundId:    clone.Id,
						FlowOverride: link.FlowOverride,
					})
				}
				_ = db.Create(&clonedLinks).Error
			}
			inboundIDs = append(inboundIDs, clone.Id)
			inboundTags = append(inboundTags, clone.Tag)
			routes = append(routes, map[string]any{
				"type":        "field",
				"inboundTag":  []string{clone.Tag},
				"outboundTag": outTag,
			})
			nextPort++
		}
	}

	// Inject inboundTag -> outboundTag rules into xrayTemplateConfig
	tpl, err := s.GetXrayConfigTemplate()
	if err != nil {
		return nil, err
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(tpl), &cfg); err != nil {
		return nil, fmt.Errorf("invalid xray template: %w", err)
	}

	// Upsert any unsaved Surfshark outbounds passed directly from the UI so
	// routing rules never reference a missing outboundTag or lose unsaved state.
	rawOutbounds, _ := cfg["outbounds"].([]any)
	outIndexByTag := map[string]int{}
	for i, ro := range rawOutbounds {
		if m, ok := ro.(map[string]any); ok {
			if t, _ := m["tag"].(string); t != "" {
				outIndexByTag[t] = i
			}
		}
	}
	for _, newOb := range req.Outbounds {
		t, _ := newOb["tag"].(string)
		if t == "" {
			continue
		}
		if idx, exists := outIndexByTag[t]; exists {
			rawOutbounds[idx] = newOb
		} else {
			outIndexByTag[t] = len(rawOutbounds)
			rawOutbounds = append(rawOutbounds, newOb)
		}
	}
	cfg["outbounds"] = rawOutbounds

	for _, r := range routes {
		ot, _ := r["outboundTag"].(string)
		if _, exists := outIndexByTag[ot]; !exists {
			return nil, common.NewErrorf("outbound tag %q not found in Xray config; save outbounds first", ot)
		}
	}

	routing, _ := cfg["routing"].(map[string]any)
	if routing == nil {
		routing = map[string]any{}
		cfg["routing"] = routing
	}
	existingRules, _ := routing["rules"].([]any)
	newRuleInboundSet := map[string]bool{}
	for _, t := range inboundTags {
		newRuleInboundSet[t] = true
	}
	filtered := make([]any, 0, len(existingRules)+len(routes))
	for _, r := range routes {
		filtered = append(filtered, r)
	}
	for _, er := range existingRules {
		m, ok := er.(map[string]any)
		if !ok {
			filtered = append(filtered, er)
			continue
		}
		if tags, ok := m["inboundTag"].([]any); ok && len(tags) == 1 {
			if ts, ok := tags[0].(string); ok && newRuleInboundSet[ts] {
				continue
			}
		}
		filtered = append(filtered, er)
	}
	routing["rules"] = filtered
	updatedTpl, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := s.SaveXrayConfigTemplate(string(updatedTpl)); err != nil {
		return nil, err
	}
	xraySvc := &service.XrayService{}
	if err := xraySvc.RestartXray(true); err != nil {
		xraySvc.SetToNeedRestart()
	}

	result := &SurfsharkPerUserResult{
		InboundIDs:      inboundIDs,
		InboundTags:     inboundTags,
		RoutingRulesAdd: len(routes),
	}

	if req.CreateSubBalancer && len(inboundIDs) > 0 {
		remark := strings.TrimSpace(req.BalancerRemark)
		if remark == "" {
			remark = "Smart Auto-Best (Surfshark)"
		}
		sbSvc := &service.SubBalancerService{}
		sb, err := sbSvc.Create(&model.SubBalancer{
			Remark:     remark,
			Strategy:   "leastPing",
			InboundIds: inboundIDs,
			Enabled:    true,
			SortOrder:  1,
		})
		if err != nil {
			return nil, err
		}
		result.SubBalancerID = sb.Id
		result.SubBalancerName = sb.Remark
	}
	return result, nil
}
