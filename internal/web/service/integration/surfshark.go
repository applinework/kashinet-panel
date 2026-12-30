package integration

import (
	"context"
	"crypto/tls"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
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
	surfsharkDefaultAddress             = "10.14.0.2/32"
	surfsharkDefaultPort                = 51820
	surfsharkDefaultMTU                 = 1360
	surfsharkDirectMTU                  = 1400
	surfsharkHybridMTU                  = 1340
	surfsharkCacheTTL                   = 5 * time.Minute
	surfsharkMaxBench                   = 150
	surfsharkDefaultBench               = 8
	surfsharkBenchChunkSize             = 4
	surfsharkEstPhoneOverheadTunneled   = int64(95)
	surfsharkEstPhoneOverheadDirect     = int64(75)
	surfsharkEstPhoneOverheadIranServer = int64(20)
	surfsharkYouTubeAdFreeTag           = "ss-yt-adfree"
	surfsharkYouTubeTagPrefix           = "ss-yt-"
	surfsharkYouTubeBalancerTag         = "surfshark-yt-auto"
)

var (
	//go:embed surfshark_clusters_fallback.json
	surfsharkEmbeddedClustersJSON []byte

	surfsharkYouTubeAdFreeCountries = []string{"AL", "MD", "BA", "AM", "BS", "KH", "MN", "MO"}
	surfsharkDefaultDNS             = []string{"162.252.172.57", "149.154.159.92"}
	surfsharkAPIBase                = "https://api.surfshark.com"
	surfsharkHTTPClient             = &http.Client{Timeout: 15 * time.Second}
	surfsharkTagSanitRe             = regexp.MustCompile(`[^a-z0-9-]+`)

	surfsharkCacheMu   sync.Mutex
	surfsharkCacheData []SurfsharkCluster
	surfsharkCacheAt   time.Time

	surfsharkRotateMu sync.Mutex

	// surfsharkPrimaryHubs prioritizes high-capacity Tier-1 European IXP hubs
	// so low-load secondary cities never crowd out the fastest low-ping nodes.
	surfsharkPrimaryHubs = map[string]int{
		"de-fra.prod.surfshark.com": 1,
		"nl-ams.prod.surfshark.com": 2,
		"fr-par.prod.surfshark.com": 3,
		"ch-zur.prod.surfshark.com": 4,
		"be-bru.prod.surfshark.com": 5,
		"at-vie.prod.surfshark.com": 6,
		"de-ber.prod.surfshark.com": 7,
		"lu-ste.prod.surfshark.com": 8,
		"it-mil.prod.surfshark.com": 9,
	}

	surfsharkGuardMu               sync.Mutex
	surfsharkDegradeCandidate      string
	surfsharkDegradeStreak         int
	surfsharkYTDegradeCandidate    string
	surfsharkYTDegradeStreak       int
	surfsharkDeadPoolStreak        int
	surfsharkLastEmergencyRotateAt time.Time

	surfsharkBatchRunner = outbound.WithOutboundsBatchClients

	surfsharkDoHCacheMu    sync.Mutex
	surfsharkDoHCache      = map[string]surfsharkDoHCacheEntry{}
	surfsharkDoHLookupFunc = querySurfsharkDoHProviders
	surfsharkDoHProviders  = []surfsharkDoHProvider{
		{DialAddr: "94.140.14.14:443", ServerName: "dns.adguard-dns.com", URLFormat: "https://94.140.14.14/resolve?name=%s&type=A"},
		{DialAddr: "1.1.1.1:443", ServerName: "cloudflare-dns.com", URLFormat: "https://1.1.1.1/dns-query?name=%s&type=A"},
		{DialAddr: "8.8.8.8:443", ServerName: "dns.google", URLFormat: "https://8.8.8.8/resolve?name=%s&type=A"},
		{DialAddr: "1.1.1.1:443", ServerName: "", URLFormat: "https://1.1.1.1/dns-query?name=%s&type=A"},
		{DialAddr: "8.8.8.8:443", ServerName: "", URLFormat: "https://8.8.8.8/resolve?name=%s&type=A"},
	}

	surfsharkEmbeddedIPOnce sync.Once
	surfsharkEmbeddedIPMap  map[string]string
)

func surfsharkEmbeddedIPs() map[string]string {
	surfsharkEmbeddedIPOnce.Do(func() {
		surfsharkEmbeddedIPMap = make(map[string]string)
		var arr []struct {
			ConnectionName string `json:"connectionName"`
			ResolvedIP     string `json:"resolvedIp"`
		}
		if err := json.Unmarshal(surfsharkEmbeddedClustersJSON, &arr); err == nil {
			for _, item := range arr {
				if clean, ok := isCleanPublicIPv4(item.ResolvedIP); ok && item.ConnectionName != "" {
					surfsharkEmbeddedIPMap[strings.ToLower(strings.TrimSpace(item.ConnectionName))] = clean
				}
			}
		}
	})
	return surfsharkEmbeddedIPMap
}

type surfsharkDoHProvider struct {
	DialAddr   string
	ServerName string
	URLFormat  string
}

type surfsharkDoHCacheEntry struct {
	ip        string
	expiresAt time.Time
}

const surfsharkDoHCacheTTL = 10 * time.Minute

func isCleanPublicIPv4(ipStr string) (string, bool) {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return "", false
	}
	v4 := ip.To4()
	if v4 == nil {
		return "", false
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
		return "", false
	}
	// Reject FakeIP 198.18.0.0/15 and CGNAT 100.64.0.0/10.
	if v4[0] == 198 && (v4[1] == 18 || v4[1] == 19) {
		return "", false
	}
	if v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
		return "", false
	}
	return v4.String(), true
}

func querySurfsharkDoHProviders(ctx context.Context, host string) (string, error) {
	var lastErr error
	for _, p := range surfsharkDoHProviders {
		p := p
		dialer := &net.Dialer{Timeout: 3500 * time.Millisecond}
		tr := &http.Transport{
			TLSClientConfig: &tls.Config{
				ServerName:         p.ServerName,
				InsecureSkipVerify: p.ServerName == "",
			},
		}
		if p.DialAddr != "" {
			tr.DialContext = func(c context.Context, network, _ string) (net.Conn, error) {
				return dialer.DialContext(c, network, p.DialAddr)
			}
		}
		cl := &http.Client{Transport: tr, Timeout: 4000 * time.Millisecond}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf(p.URLFormat, url.QueryEscape(host)), nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("Accept", "application/dns-json")
		resp, err := cl.Do(req)
		if err != nil {
			tr.CloseIdleConnections()
			lastErr = err
			continue
		}
		var body struct {
			Status int `json:"Status"`
			Answer []struct {
				Type int    `json:"type"`
				Data string `json:"data"`
			} `json:"Answer"`
		}
		decErr := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body)
		_ = resp.Body.Close()
		tr.CloseIdleConnections()
		if decErr != nil {
			lastErr = decErr
			continue
		}
		for _, ans := range body.Answer {
			if ans.Type == 1 {
				if clean, ok := isCleanPublicIPv4(ans.Data); ok {
					return clean, nil
				}
			}
		}
		lastErr = fmt.Errorf("doh provider %s returned no clean IPv4 for %s", p.ServerName, host)
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no DoH providers configured")
	}
	return "", lastErr
}

// ResolveSurfsharkHostIP resolves a Surfshark hostname to a clean public IPv4
// via direct-IP encrypted DoH (bypassing poisoned OS port-53 DNS).
func ResolveSurfsharkHostIP(ctx context.Context, host string) (string, error) {
	h := strings.ToLower(strings.TrimSpace(host))
	if hh, _, err := net.SplitHostPort(h); err == nil {
		h = strings.TrimSpace(hh)
	}
	h = strings.Trim(h, "[]")
	if h == "" {
		return "", common.NewError("empty host")
	}
	if clean, ok := isCleanPublicIPv4(h); ok {
		return clean, nil
	}
	surfsharkDoHCacheMu.Lock()
	if entry, ok := surfsharkDoHCache[h]; ok && time.Now().Before(entry.expiresAt) {
		surfsharkDoHCacheMu.Unlock()
		return entry.ip, nil
	}
	surfsharkDoHCacheMu.Unlock()

	ip, err := surfsharkDoHLookupFunc(ctx, h)
	if err != nil {
		if fallbackIP, ok := surfsharkEmbeddedIPs()[h]; ok {
			if clean, ok2 := isCleanPublicIPv4(fallbackIP); ok2 {
				return clean, nil
			}
		}
		return "", err
	}
	clean, ok := isCleanPublicIPv4(ip)
	if !ok {
		return "", fmt.Errorf("resolved IP %q is not a clean public IPv4", ip)
	}
	surfsharkDoHCacheMu.Lock()
	surfsharkDoHCache[h] = surfsharkDoHCacheEntry{ip: clean, expiresAt: time.Now().Add(surfsharkDoHCacheTTL)}
	surfsharkDoHCacheMu.Unlock()
	return clean, nil
}

// ResolveSurfsharkHostsMap resolves a list of Surfshark hostnames concurrently
// over encrypted DoH and returns a map of original hostname -> clean IPv4.
func ResolveSurfsharkHostsMap(hosts []string) map[string]string {
	out := make(map[string]string)
	var mu sync.Mutex
	seen := make(map[string]bool)
	var unique []string
	for _, raw := range hosts {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if seen[key] {
			continue
		}
		seen[key] = true
		unique = append(unique, trimmed)
	}
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for _, h := range unique {
		wg.Add(1)
		go func(host string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if ip, err := ResolveSurfsharkHostIP(ctx, host); err == nil && ip != "" {
				mu.Lock()
				out[host] = ip
				mu.Unlock()
			}
		}(h)
	}
	wg.Wait()
	return out
}

// SurfsharkIranServer defines a named Iran server or tunnel gateway to measure RTT against.
type SurfsharkIranServer struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

// SurfsharkAutoRotateConfig defines scheduled Autopilot benchmark & rotation settings.
type SurfsharkAutoRotateConfig struct {
	Enabled           bool     `json:"enabled"`
	IntervalHours     int      `json:"intervalHours"` // 1, 3, 6, 12, 24
	TopN              int      `json:"topN"`          // default 6
	Scope             string   `json:"scope"`         // nearby | all | custom
	CountryCodes      []string `json:"countryCodes,omitempty"`
	MinPingMs         int64    `json:"minPingMs,omitempty"`
	MaxPingMs         int64    `json:"maxPingMs,omitempty"`
	MaxJitterMs       int64    `json:"maxJitterMs,omitempty"`
	TargetInboundID   int      `json:"targetInboundId,omitempty"`
	TargetInboundIDs  []int    `json:"targetInboundIds,omitempty"`
	BlockQUIC         bool     `json:"blockQuic"`
	AdaptiveMTU       *bool    `json:"adaptiveMtu,omitempty"`
	LastRotateAt      int64    `json:"lastRotateAt,omitempty"`
	LastRotateSummary string   `json:"lastRotateSummary,omitempty"`
	LastRotateTags    []string `json:"lastRotateTags,omitempty"`
}

func (c SurfsharkAutoRotateConfig) adaptiveMTUEnabled() bool {
	return c.AdaptiveMTU == nil || *c.AdaptiveMTU
}

func (c SurfsharkAutoRotateConfig) effectiveTargetInboundIDs() []int {
	seen := make(map[int]bool)
	var out []int
	if c.TargetInboundID > 0 {
		seen[c.TargetInboundID] = true
		out = append(out, c.TargetInboundID)
	}
	for _, id := range c.TargetInboundIDs {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func (c SurfsharkAutoRotateConfig) effectivePingBounds() (minMs, maxMs, maxJitter int64) {
	minMs = c.MinPingMs
	if minMs <= 0 {
		minMs = 30
	}
	maxMs = c.MaxPingMs
	if maxMs <= 0 {
		maxMs = 190
	}
	if maxMs < minMs {
		maxMs = minMs + 100
	}
	maxJitter = c.MaxJitterMs
	if maxJitter <= 0 {
		maxJitter = 20
	}
	return minMs, maxMs, maxJitter
}

// SurfsharkService manages Surfshark WireGuard credentials, live cluster catalog,
// multi-packet/MTU benchmarking, scheduled Autopilot rotation, and smart routing.
type SurfsharkService struct {
	service.SettingService
}

// SurfsharkYouTubeAdFreeConfig stores Ad-Free YouTube routing state.
type SurfsharkYouTubeAdFreeConfig struct {
	Enabled            bool     `json:"enabled"`
	Mode               string   `json:"mode"` // split | outbound_only
	CountryCodes       []string `json:"countryCodes,omitempty"`
	OutboundTag        string   `json:"outboundTag,omitempty"`
	BalancerTag        string   `json:"balancerTag,omitempty"`
	ActiveTags         []string `json:"activeTags,omitempty"`
	ActiveCluster      string   `json:"activeCluster,omitempty"`
	ActiveLocation     string   `json:"activeLocation,omitempty"`
	ActivePingMs       int64    `json:"activePingMs,omitempty"`
	ActiveMbps         float64  `json:"activeMbps,omitempty"`
	KeyConflictWarning string   `json:"keyConflictWarning,omitempty"`
	UpdatedAt          int64    `json:"updatedAt,omitempty"`
}

// SurfsharkYouTubeAdFreeRequest configures Ad-Free YouTube outbound and split-routing.
type SurfsharkYouTubeAdFreeRequest struct {
	Enabled        bool     `json:"enabled"`
	Mode           string   `json:"mode"`
	ConnectionName string   `json:"connectionName"`
	CountryCodes   []string `json:"countryCodes"`
	MaxLocations   int      `json:"maxLocations,omitempty"`
}

// SurfsharkConfPeer represents a [Peer] entry parsed from a WireGuard .conf file.
type SurfsharkConfPeer struct {
	PublicKey      string `json:"publicKey"`
	Endpoint       string `json:"endpoint"`
	ConnectionName string `json:"connectionName"`
	CountryCode    string `json:"countryCode,omitempty"`
	ResolvedIP     string `json:"resolvedIp,omitempty"`
}

// SurfsharkKeyEntry holds one WireGuard identity in the Multi-Key Pool.
type SurfsharkKeyEntry struct {
	Label      string `json:"label,omitempty"`
	PrivateKey string `json:"privateKey"`
	PublicKey  string `json:"publicKey"`
}

// SurfsharkKeyUsage reports which outbounds and inbounds are using one WireGuard key.
type SurfsharkKeyUsage struct {
	Label     string   `json:"label"`
	PublicKey string   `json:"publicKey"`
	Outbounds []string `json:"outbounds,omitempty"`
	Inbounds  []string `json:"inbounds,omitempty"`
	Status    string   `json:"status"` // free | assigned | conflict
}

// SurfsharkKeyConflict describes a WireGuard key reused across multiple outbounds or direct inbounds.
type SurfsharkKeyConflict struct {
	KeyLabel  string   `json:"keyLabel"`
	PublicKey string   `json:"publicKey"`
	Outbounds []string `json:"outbounds,omitempty"`
	Inbounds  []string `json:"inbounds,omitempty"`
	Reason    string   `json:"reason"` // multiple_outbounds | multiple_inbounds | both
}

// SurfsharkKeyAudit summarizes key pool utilization and duplicate-key conflicts.
type SurfsharkKeyAudit struct {
	TotalKeys    int                    `json:"totalKeys"`
	AssignedKeys int                    `json:"assignedKeys"`
	FreeKeys     int                    `json:"freeKeys"`
	KeyUsage     []SurfsharkKeyUsage    `json:"keyUsage"`
	Conflicts    []SurfsharkKeyConflict `json:"conflicts,omitempty"`
}

// SurfsharkCredentials holds the stored Surfshark WireGuard identity and mode.
type SurfsharkCredentials struct {
	PrivateKey         string                       `json:"privateKey"`
	PublicKey          string                       `json:"publicKey"`
	ExtraKeys          []SurfsharkKeyEntry          `json:"extraKeys,omitempty"`
	Address            string                       `json:"address"`
	DNS                []string                     `json:"dns"`
	ConnectionMode     string                       `json:"connectionMode"` // tunneled | direct | hybrid
	IranServerAddr     string                       `json:"iranServerAddr,omitempty"`
	IranServers        []SurfsharkIranServer        `json:"iranServers,omitempty"`
	ResolveDirectIP    bool                         `json:"resolveDirectIp"`
	AutoRotate         SurfsharkAutoRotateConfig    `json:"autoRotate"`
	YouTubeAdFree      SurfsharkYouTubeAdFreeConfig `json:"youtubeAdFree"`
	IKEv2              SurfsharkIKEv2Config         `json:"ikev2"`
	RecommendedMTU     int                          `json:"recommendedMtu"`
	KernelTunSupported bool                         `json:"kernelTunSupported"`
	HasKey             bool                         `json:"hasKey"`
	UpdatedAt          int64                        `json:"updatedAt"`
	ParsedPeers        []SurfsharkConfPeer          `json:"parsedPeers,omitempty"`
	KeyAudit           *SurfsharkKeyAudit           `json:"keyAudit,omitempty"`
}

// KeyPool returns all unique valid WireGuard keys (Primary first, then ExtraKeys).
func (c *SurfsharkCredentials) KeyPool() []SurfsharkKeyEntry {
	if c == nil {
		return nil
	}
	var pool []SurfsharkKeyEntry
	seen := make(map[string]bool)
	if !isPlaceholderWireGuardKey(c.PrivateKey) {
		pub := strings.TrimSpace(c.PublicKey)
		if pub == "" {
			if p, err := wgutil.PublicKeyFromPrivate(c.PrivateKey); err == nil {
				pub = p
			}
		}
		if pub != "" {
			seen[pub] = true
		}
		pool = append(pool, SurfsharkKeyEntry{
			Label:      "Primary",
			PrivateKey: strings.TrimSpace(c.PrivateKey),
			PublicKey:  pub,
		})
	}
	for _, ek := range c.ExtraKeys {
		if isPlaceholderWireGuardKey(ek.PrivateKey) {
			continue
		}
		pub := strings.TrimSpace(ek.PublicKey)
		if pub == "" {
			if p, err := wgutil.PublicKeyFromPrivate(ek.PrivateKey); err == nil {
				pub = p
			} else {
				continue
			}
		}
		if seen[pub] {
			continue
		}
		seen[pub] = true
		pool = append(pool, SurfsharkKeyEntry{
			Label:      strings.TrimSpace(ek.Label),
			PrivateKey: strings.TrimSpace(ek.PrivateKey),
			PublicKey:  pub,
		})
	}
	return pool
}

// PrivateKeyForIndex selects a dedicated key from the Multi-Key Pool in round-robin order.
func (c *SurfsharkCredentials) PrivateKeyForIndex(i int) string {
	pool := c.KeyPool()
	if len(pool) == 0 {
		return c.PrivateKey
	}
	if i < 0 {
		i = 0
	}
	return pool[i%len(pool)].PrivateKey
}

// AllocateUniqueKey picks an unused key from KeyPool; reused is true only when exhausted.
func AllocateUniqueKey(creds *SurfsharkCredentials, usedKeys map[string]bool, existingKey string) (privKey string, reused bool) {
	if creds == nil {
		return "", false
	}
	pool := creds.KeyPool()
	if len(pool) == 0 {
		pk := strings.TrimSpace(creds.PrivateKey)
		if usedKeys != nil && pk != "" {
			reused = usedKeys[pk]
			usedKeys[pk] = true
		}
		return pk, reused
	}
	if ek := strings.TrimSpace(existingKey); ek != "" {
		for _, k := range pool {
			if k.PrivateKey == ek && !usedKeys[ek] {
				usedKeys[ek] = true
				return ek, false
			}
		}
	}
	for _, k := range pool {
		if !usedKeys[k.PrivateKey] {
			usedKeys[k.PrivateKey] = true
			return k.PrivateKey, false
		}
	}
	pk := creds.PrivateKeyForIndex(len(usedKeys))
	if usedKeys != nil {
		usedKeys[pk] = true
	}
	return pk, true
}

func isSurfsharkManagedOutboundTag(tag string) bool {
	return strings.HasPrefix(tag, "surfshark-") || strings.HasPrefix(tag, surfsharkYouTubeTagPrefix) || tag == surfsharkYouTubeAdFreeTag
}

func isYouTubeAdFreeOutboundTag(tag string) bool {
	return tag == surfsharkYouTubeAdFreeTag || strings.HasPrefix(tag, surfsharkYouTubeTagPrefix)
}

func isYouTubeAdFreeRule(m map[string]any) bool {
	if ot, _ := m["outboundTag"].(string); isYouTubeAdFreeOutboundTag(ot) {
		return true
	}
	if bt, _ := m["balancerTag"].(string); bt == surfsharkYouTubeBalancerTag {
		return true
	}
	return false
}

// AuditKeyUsage inspects Xray template outbounds, balancers, and routing rules to detect
// WireGuard keys reused across multiple outbounds or direct-bound across multiple inbounds.
func AuditKeyUsage(creds *SurfsharkCredentials, tpl string) *SurfsharkKeyAudit {
	pool := creds.KeyPool()
	audit := &SurfsharkKeyAudit{
		TotalKeys: len(pool),
		KeyUsage:  make([]SurfsharkKeyUsage, 0, len(pool)),
	}
	type keyAcc struct {
		label          string
		pubKey         string
		outbounds      []string
		outSeen        map[string]bool
		inbounds       []string
		inSeen         map[string]bool
		directInbounds []string
		directSeen     map[string]bool
	}
	accByPriv := make(map[string]*keyAcc, len(pool))
	order := make([]string, 0, len(pool))
	for _, k := range pool {
		accByPriv[k.PrivateKey] = &keyAcc{
			label:      k.Label,
			pubKey:     k.PublicKey,
			outSeen:    map[string]bool{},
			inSeen:     map[string]bool{},
			directSeen: map[string]bool{},
		}
		order = append(order, k.PrivateKey)
	}

	var parsed struct {
		Outbounds []struct {
			Tag      string `json:"tag"`
			Protocol string `json:"protocol"`
			Settings struct {
				SecretKey string `json:"secretKey"`
			} `json:"settings"`
		} `json:"outbounds"`
		Routing struct {
			Balancers []struct {
				Tag      string   `json:"tag"`
				Selector []string `json:"selector"`
			} `json:"balancers"`
			Rules []struct {
				InboundTag  []string `json:"inboundTag"`
				OutboundTag string   `json:"outboundTag"`
				BalancerTag string   `json:"balancerTag"`
			} `json:"rules"`
		} `json:"routing"`
	}
	if strings.TrimSpace(tpl) != "" && json.Unmarshal([]byte(tpl), &parsed) == nil {
		outTagToPriv := make(map[string]string)
		for _, ob := range parsed.Outbounds {
			if ob.Protocol != "wireguard" {
				continue
			}
			pk := strings.TrimSpace(ob.Settings.SecretKey)
			tag := strings.TrimSpace(ob.Tag)
			if pk == "" || tag == "" {
				continue
			}
			acc, ok := accByPriv[pk]
			if !ok {
				pub, _ := wgutil.PublicKeyFromPrivate(pk)
				acc = &keyAcc{
					label:      "External",
					pubKey:     pub,
					outSeen:    map[string]bool{},
					inSeen:     map[string]bool{},
					directSeen: map[string]bool{},
				}
				accByPriv[pk] = acc
				order = append(order, pk)
			}
			if !acc.outSeen[tag] {
				acc.outSeen[tag] = true
				acc.outbounds = append(acc.outbounds, tag)
			}
			outTagToPriv[tag] = pk
		}
		balToOutTags := make(map[string][]string, len(parsed.Routing.Balancers))
		for _, bal := range parsed.Routing.Balancers {
			if bal.Tag == "" {
				continue
			}
			var matched []string
			seen := map[string]bool{}
			for _, sel := range bal.Selector {
				for outTag := range outTagToPriv {
					if (outTag == sel || strings.HasPrefix(outTag, sel)) && !seen[outTag] {
						seen[outTag] = true
						matched = append(matched, outTag)
					}
				}
			}
			balToOutTags[bal.Tag] = matched
		}
		for _, rule := range parsed.Routing.Rules {
			if len(rule.InboundTag) == 0 {
				continue
			}
			if rule.OutboundTag != "" {
				if pk, ok := outTagToPriv[rule.OutboundTag]; ok {
					acc := accByPriv[pk]
					for _, ib := range rule.InboundTag {
						if ib == "" || ib == "api" {
							continue
						}
						if !acc.inSeen[ib] {
							acc.inSeen[ib] = true
							acc.inbounds = append(acc.inbounds, ib)
						}
						if !acc.directSeen[ib] {
							acc.directSeen[ib] = true
							acc.directInbounds = append(acc.directInbounds, ib)
						}
					}
				}
			}
			if rule.BalancerTag != "" {
				for _, outTag := range balToOutTags[rule.BalancerTag] {
					if pk, ok := outTagToPriv[outTag]; ok {
						acc := accByPriv[pk]
						for _, ib := range rule.InboundTag {
							if ib == "" || ib == "api" {
								continue
							}
							if !acc.inSeen[ib] {
								acc.inSeen[ib] = true
								acc.inbounds = append(acc.inbounds, ib)
							}
						}
					}
				}
			}
		}
	}

	for _, pk := range order {
		acc := accByPriv[pk]
		sort.Strings(acc.outbounds)
		sort.Strings(acc.inbounds)
		sort.Strings(acc.directInbounds)
		multiOut := len(acc.outbounds) >= 2
		multiDirectIn := len(acc.directInbounds) >= 2
		status := "free"
		if len(acc.outbounds) == 1 && !multiDirectIn {
			status = "assigned"
			audit.AssignedKeys++
		} else if multiOut || multiDirectIn {
			status = "conflict"
			audit.AssignedKeys++
			reason := "multiple_outbounds"
			if multiOut && multiDirectIn {
				reason = "both"
			} else if multiDirectIn {
				reason = "multiple_inbounds"
			}
			conflictInbounds := acc.directInbounds
			if len(conflictInbounds) == 0 {
				conflictInbounds = acc.inbounds
			}
			audit.Conflicts = append(audit.Conflicts, SurfsharkKeyConflict{
				KeyLabel:  acc.label,
				PublicKey: acc.pubKey,
				Outbounds: acc.outbounds,
				Inbounds:  conflictInbounds,
				Reason:    reason,
			})
		} else {
			audit.FreeKeys++
		}
		audit.KeyUsage = append(audit.KeyUsage, SurfsharkKeyUsage{
			Label:     acc.label,
			PublicKey: acc.pubKey,
			Outbounds: acc.outbounds,
			Inbounds:  acc.inbounds,
			Status:    status,
		})
	}
	return audit
}

// GetKeyAudit returns the live WireGuard key utilization and conflict report.
func (s *SurfsharkService) GetKeyAudit() (*SurfsharkKeyAudit, error) {
	creds, err := s.GetData()
	if err != nil {
		return nil, err
	}
	tpl, _ := s.GetXrayConfigTemplate()
	return AuditKeyUsage(creds, tpl), nil
}

// AutoFixKeyConflicts reassigns colliding Surfshark outbounds to unique free keys from KeyPool.
func (s *SurfsharkService) AutoFixKeyConflicts() (*SurfsharkKeyAudit, error) {
	creds, err := s.GetData()
	if err != nil {
		return nil, err
	}
	if !creds.HasKey {
		return nil, common.NewError("Surfshark PrivateKey is not configured")
	}
	tpl, err := s.GetXrayConfigTemplate()
	if err != nil {
		return nil, err
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(tpl), &cfg); err != nil {
		return nil, fmt.Errorf("invalid xray template: %w", err)
	}
	rawOutbounds, _ := cfg["outbounds"].([]any)
	usedKeys := make(map[string]bool)
	changed := false

	for i, ro := range rawOutbounds {
		m, ok := ro.(map[string]any)
		if !ok {
			continue
		}
		proto, _ := m["protocol"].(string)
		tag, _ := m["tag"].(string)
		if proto != "wireguard" || !isSurfsharkManagedOutboundTag(tag) {
			continue
		}
		settings, _ := m["settings"].(map[string]any)
		if settings == nil {
			continue
		}
		curKey, _ := settings["secretKey"].(string)
		nextKey, _ := AllocateUniqueKey(creds, usedKeys, curKey)
		if nextKey != "" && nextKey != curKey {
			settings["secretKey"] = nextKey
			m["settings"] = settings
			rawOutbounds[i] = m
			changed = true
		}
	}
	if changed {
		cfg["outbounds"] = rawOutbounds
		updatedTpl, mErr := json.MarshalIndent(cfg, "", "  ")
		if mErr != nil {
			return nil, mErr
		}
		if err := s.SaveXrayConfigTemplate(string(updatedTpl)); err != nil {
			return nil, err
		}
		tpl = string(updatedTpl)
		xraySvc := &service.XrayService{}
		if err := xraySvc.RestartXray(false); err != nil {
			xraySvc.SetToNeedRestart()
		}
	}
	return AuditKeyUsage(creds, tpl), nil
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
	ResolvedIP     string   `json:"resolvedIp,omitempty"`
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
	ResolveDirectIP  *bool    `json:"resolveDirectIp,omitempty"`
}

// SurfsharkServerBenchResult stores multi-packet probe outcomes for one cluster.
type SurfsharkServerBenchResult struct {
	ConnectionName       string  `json:"connectionName"`
	Country              string  `json:"country"`
	CountryCode          string  `json:"countryCode"`
	Location             string  `json:"location"`
	PubKey               string  `json:"pubKey"`
	ResolvedIP           string  `json:"resolvedIp,omitempty"`
	Load                 int     `json:"load"`
	MTU                  int     `json:"mtu"`
	Success              bool    `json:"success"`
	PingMs               int64   `json:"pingMs"`
	IranPingMs           int64   `json:"iranPingMs,omitempty"`
	EstimatedPhonePingMs int64   `json:"estimatedPhonePingMs"`
	ZeroJitter           bool    `json:"zeroJitter"`
	JitterMs             int64   `json:"jitterMs"`
	Packet4KMs           int64   `json:"packet4kMs"`
	Packet64KMs          int64   `json:"packet64kMs"`
	FragmentationOK      bool    `json:"fragmentationOk"`
	DownloadMbps         float64 `json:"downloadMbps"`
	Score                float64 `json:"score"`
	Error                string  `json:"error,omitempty"`
	DeepProbed           bool    `json:"-"`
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
	Mode                  string                   `json:"mode"` // single_port | clone | bind
	BaseInboundID         int                      `json:"baseInboundId"`
	BaseInboundIDs        []int                    `json:"baseInboundIds,omitempty"`
	Countries             []SurfsharkCountryTarget `json:"countries"`
	Outbounds             []map[string]any         `json:"outbounds,omitempty"`
	CreateSubBalancer     bool                     `json:"createSubBalancer"`
	BalancerRemark        string                   `json:"balancerRemark"`
	AppAwareObservatory   *bool                    `json:"appAwareObservatory,omitempty"`
	BlockQUIC             *bool                    `json:"blockQuic,omitempty"`
	HideCountriesInRawSub bool                     `json:"hideCountriesInRawSub,omitempty"`
	PruneStaleSurfshark   bool                     `json:"pruneStaleSurfshark,omitempty"`
}

func (r SurfsharkPerUserRequest) effectiveBaseInboundIDs() []int {
	seen := make(map[int]bool)
	var out []int
	if r.BaseInboundID > 0 {
		seen[r.BaseInboundID] = true
		out = append(out, r.BaseInboundID)
	}
	for _, id := range r.BaseInboundIDs {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// SurfsharkPerUserResult summarizes created/bound inbounds, hosts, routing rules, and SubBalancer.
type SurfsharkPerUserResult struct {
	InboundIDs      []int                  `json:"inboundIds"`
	InboundTags     []string               `json:"inboundTags"`
	SinglePortHosts int                    `json:"singlePortHosts,omitempty"`
	RoutingRulesAdd int                    `json:"routingRulesAdded"`
	SubBalancerID   int                    `json:"subBalancerId,omitempty"`
	SubBalancerName string                 `json:"subBalancerName,omitempty"`
	KeyConflicts    []SurfsharkKeyConflict `json:"keyConflicts,omitempty"`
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

func isPlaceholderWireGuardKey(val string) bool {
	s := strings.ToLower(strings.TrimSpace(val))
	if s == "" {
		return true
	}
	return strings.Contains(s, "<") || strings.Contains(s, ">") || strings.Contains(s, "insert") || strings.Contains(s, "private_key")
}

// ParseSurfsharkConfPeers extracts [Peer] blocks from a WireGuard .conf payload.
func ParseSurfsharkConfPeers(input string) []SurfsharkConfPeer {
	var peers []SurfsharkConfPeer
	var cur *SurfsharkConfPeer
	flush := func() {
		if cur != nil && (cur.Endpoint != "" || cur.ConnectionName != "") && cur.PublicKey != "" {
			if cur.Endpoint == "" {
				cur.Endpoint = fmt.Sprintf("%s:%d", cur.ConnectionName, surfsharkDefaultPort)
			}
			peers = append(peers, *cur)
		}
		cur = nil
	}
	for line := range strings.SplitSeq(input, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			if strings.EqualFold(line, "[peer]") {
				flush()
				cur = &SurfsharkConfPeer{}
			} else {
				flush()
			}
			continue
		}
		if cur == nil {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(k))
		val := strings.TrimSpace(v)
		switch key {
		case "publickey":
			cur.PublicKey = val
		case "endpoint":
			host := val
			if h, _, err := net.SplitHostPort(val); err == nil && strings.TrimSpace(h) != "" {
				host = strings.TrimSpace(h)
				cur.Endpoint = val
			} else {
				host = strings.Trim(strings.TrimSpace(val), "[]")
				cur.Endpoint = fmt.Sprintf("%s:%d", host, surfsharkDefaultPort)
			}
			cur.ConnectionName = host
			if cc, _, ok := strings.Cut(host, "-"); ok && len(cc) == 2 {
				cur.CountryCode = strings.ToUpper(cc)
			}
		}
	}
	flush()
	return peers
}

// ParseSurfsharkInput accepts either a full WireGuard .conf file or a raw base64 PrivateKey.
func ParseSurfsharkInput(input string, mode string) (*SurfsharkCredentials, error) {
	return ParseSurfsharkInputWithFallback(input, mode, "")
}

// ParseSurfsharkInputWithFallback parses a WireGuard .conf or raw PrivateKey,
// falling back to fallbackPrivateKey when the .conf contains a placeholder key
// such as "<insert_your_private_key_here>".
func ParseSurfsharkInputWithFallback(input string, mode string, fallbackPrivateKey string) (*SurfsharkCredentials, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return nil, common.NewError("Surfshark WireGuard private key or .conf content is required")
	}
	mode = normalizeConnectionMode(mode)
	creds := &SurfsharkCredentials{
		Address:            surfsharkDefaultAddress,
		DNS:                slices.Clone(surfsharkDefaultDNS),
		ConnectionMode:     mode,
		ResolveDirectIP:    true,
		RecommendedMTU:     defaultMTUForMode(mode),
		KernelTunSupported: !xray.KernelTunBlocked(),
		UpdatedAt:          time.Now().Unix(),
	}

	if strings.Contains(trimmed, "[Interface]") || strings.Contains(trimmed, "[Peer]") || strings.Contains(trimmed, "PrivateKey") {
		inPeerSection := false
		for line := range strings.SplitSeq(trimmed, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if strings.HasPrefix(line, "[") {
				inPeerSection = strings.EqualFold(line, "[peer]")
				continue
			}
			if inPeerSection {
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
				if !isPlaceholderWireGuardKey(val) {
					creds.PrivateKey = val
				}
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
		creds.ParsedPeers = ParseSurfsharkConfPeers(trimmed)
	} else if !isPlaceholderWireGuardKey(trimmed) {
		creds.PrivateKey = trimmed
	}

	if isPlaceholderWireGuardKey(creds.PrivateKey) && !isPlaceholderWireGuardKey(fallbackPrivateKey) {
		creds.PrivateKey = strings.TrimSpace(fallbackPrivateKey)
	}
	if isPlaceholderWireGuardKey(creds.PrivateKey) {
		return nil, common.NewError("در فایل .conf کلید خصوصی واقعی وجود ندارد (<insert_your_private_key_here>). ابتدا کلید خصوصی خود را وارد کنید یا با دکمه «ساخت جفت‌کلید جدید» کلید بسازید و PublicKey آن را در سایت سورف‌شارک ثبت کنید")
	}

	pub, err := wgutil.PublicKeyFromPrivate(creds.PrivateKey)
	if err != nil {
		return nil, common.NewErrorf("invalid WireGuard private key: %v", err)
	}
	creds.PublicKey = pub
	creds.HasKey = true
	return creds, nil
}

// ParseAndSaveCredentials parses, validates, and persists Surfshark credentials
// while preserving any saved IranServers, ResolveDirectIP, and AutoRotate settings.
func (s *SurfsharkService) ParseAndSaveCredentials(input string, mode string) (*SurfsharkCredentials, error) {
	return s.ParseAndSaveCredentialsWithOpts(input, mode, nil)
}

// ParseAndSaveCredentialsWithOpts behaves like ParseAndSaveCredentials and
// optionally updates ResolveDirectIP when provided.
func (s *SurfsharkService) ParseAndSaveCredentialsWithOpts(input string, mode string, resolveDirectIP *bool) (*SurfsharkCredentials, error) {
	prev, gErr := s.GetData()
	prevKey := ""
	if gErr == nil && prev != nil {
		prevKey = prev.PrivateKey
	}
	creds, err := ParseSurfsharkInputWithFallback(input, mode, prevKey)
	if err != nil {
		return nil, err
	}
	if gErr == nil && prev != nil {
		creds.IranServerAddr = prev.IranServerAddr
		creds.IranServers = prev.IranServers
		creds.AutoRotate = prev.AutoRotate
		creds.YouTubeAdFree = prev.YouTubeAdFree
		creds.ResolveDirectIP = prev.ResolveDirectIP
		for _, ek := range prev.ExtraKeys {
			if ek.PublicKey != creds.PublicKey {
				creds.ExtraKeys = append(creds.ExtraKeys, ek)
			}
		}
	}
	if resolveDirectIP != nil {
		creds.ResolveDirectIP = *resolveDirectIP
	}
	if creds.ResolveDirectIP && len(creds.ParsedPeers) > 0 {
		hosts := make([]string, len(creds.ParsedPeers))
		for i, p := range creds.ParsedPeers {
			hosts[i] = p.ConnectionName
		}
		ipMap := ResolveSurfsharkHostsMap(hosts)
		for i := range creds.ParsedPeers {
			creds.ParsedPeers[i].ResolvedIP = ipMap[creds.ParsedPeers[i].ConnectionName]
		}
	}
	toSave := *creds
	toSave.ParsedPeers = nil
	toSave.KeyAudit = nil
	raw, err := json.Marshal(&toSave)
	if err != nil {
		return nil, err
	}
	if err := s.SetSurfshark(string(raw)); err != nil {
		return nil, err
	}
	return creds, nil
}

// SetResolveDirectIP persists the Iran Server DoH direct-IP resolution toggle.
func (s *SurfsharkService) SetResolveDirectIP(enabled bool) (*SurfsharkCredentials, error) {
	creds, err := s.GetData()
	if err != nil {
		return nil, err
	}
	creds.ResolveDirectIP = enabled
	raw, err := json.Marshal(creds)
	if err != nil {
		return nil, err
	}
	if err := s.SetSurfshark(string(raw)); err != nil {
		return nil, err
	}
	return creds, nil
}

// SaveKeyPool validates and persists extra WireGuard keys for Multi-Key Autopilot.
func (s *SurfsharkService) SaveKeyPool(entries []SurfsharkKeyEntry) (*SurfsharkCredentials, error) {
	creds, err := s.GetData()
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	if creds.HasKey && creds.PublicKey != "" {
		seen[creds.PublicKey] = true
	}
	cleaned := make([]SurfsharkKeyEntry, 0, len(entries))
	for i, e := range entries {
		pk := strings.TrimSpace(e.PrivateKey)
		if isPlaceholderWireGuardKey(pk) {
			continue
		}
		pub, pErr := wgutil.PublicKeyFromPrivate(pk)
		if pErr != nil {
			return nil, common.NewErrorf("invalid WireGuard private key #%d: %v", i+1, pErr)
		}
		if seen[pub] {
			continue
		}
		seen[pub] = true
		label := strings.TrimSpace(e.Label)
		if label == "" {
			label = fmt.Sprintf("Key-%d", i+2)
		}
		cleaned = append(cleaned, SurfsharkKeyEntry{
			Label:      label,
			PrivateKey: pk,
			PublicKey:  pub,
		})
	}
	if !creds.HasKey && len(cleaned) > 0 {
		creds.PrivateKey = cleaned[0].PrivateKey
		creds.PublicKey = cleaned[0].PublicKey
		creds.HasKey = true
		cleaned = cleaned[1:]
	}
	creds.ExtraKeys = cleaned
	raw, err := json.Marshal(creds)
	if err != nil {
		return nil, err
	}
	if err := s.SetSurfshark(string(raw)); err != nil {
		return nil, err
	}
	return creds, nil
}

// SaveIranServers validates and persists the list of Iran servers/gateways.
func (s *SurfsharkService) SaveIranServers(servers []SurfsharkIranServer) (*SurfsharkCredentials, error) {
	creds, err := s.GetData()
	if err != nil {
		return nil, err
	}
	cleaned := make([]SurfsharkIranServer, 0, len(servers))
	for _, srv := range servers {
		addr := strings.TrimSpace(srv.Address)
		if addr == "" {
			continue
		}
		host, _ := normalizeIranTarget(addr)
		if host == "" || isPrivateIranHost(host) {
			return nil, common.NewErrorf("invalid or private Iran server address: %q", addr)
		}
		name := strings.TrimSpace(srv.Name)
		if name == "" {
			name = addr
		}
		cleaned = append(cleaned, SurfsharkIranServer{Name: name, Address: addr})
	}
	creds.IranServers = cleaned
	if len(cleaned) > 0 {
		creds.IranServerAddr = cleaned[0].Address
	} else {
		creds.IranServerAddr = ""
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

// SaveAutoRotateConfig persists scheduled Autopilot benchmark & rotation settings.
func (s *SurfsharkService) SaveAutoRotateConfig(cfg SurfsharkAutoRotateConfig) (*SurfsharkCredentials, error) {
	creds, err := s.GetData()
	if err != nil {
		return nil, err
	}
	if cfg.IntervalHours < 1 || cfg.IntervalHours > 72 {
		cfg.IntervalHours = 6
	}
	if cfg.TopN < 2 || cfg.TopN > 10 {
		cfg.TopN = 3
	}
	if cfg.TopN > 6 {
		cfg.TopN = 6
	}
	switch strings.ToLower(strings.TrimSpace(cfg.Scope)) {
	case "all":
		cfg.Scope = "all"
	case "custom":
		cfg.Scope = "custom"
	default:
		cfg.Scope = "nearby"
	}
	cfg.LastRotateAt = creds.AutoRotate.LastRotateAt
	cfg.LastRotateSummary = creds.AutoRotate.LastRotateSummary
	cfg.LastRotateTags = creds.AutoRotate.LastRotateTags
	if cfg.MinPingMs <= 0 {
		cfg.MinPingMs = 30
	}
	if cfg.MaxPingMs <= 0 {
		cfg.MaxPingMs = 190
	}
	if cfg.MaxPingMs < cfg.MinPingMs {
		cfg.MaxPingMs = cfg.MinPingMs + 100
	}
	if cfg.MaxJitterMs <= 0 {
		cfg.MaxJitterMs = 20
	}
	creds.AutoRotate = cfg
	creds.KeyAudit = nil
	raw, err := json.Marshal(creds)
	if err != nil {
		return nil, err
	}
	if err := s.SetSurfshark(string(raw)); err != nil {
		return nil, err
	}
	return creds, nil
}

// RunAutoRotate benchmarks candidate Surfshark exits against registered Iran
// servers (plus global RTT & speed) and atomically replaces surfshark-* outbounds
// in Xray with the fresh Top N winners behind App-Aware burstObservatory.
func (s *SurfsharkService) RunAutoRotate() (*SurfsharkAutoRotateConfig, error) {
	if !surfsharkRotateMu.TryLock() {
		return nil, common.NewError("Surfshark auto-rotation is already running")
	}
	defer surfsharkRotateMu.Unlock()

	creds, err := s.GetData()
	if err != nil {
		return nil, err
	}
	if !creds.HasKey {
		return nil, common.NewError("Surfshark PrivateKey is not configured")
	}
	cfg := creds.AutoRotate
	if cfg.TopN < 2 {
		cfg.TopN = 3
	}
	if cfg.TopN > 6 {
		cfg.TopN = 6
	}
	if cfg.IntervalHours < 1 {
		cfg.IntervalHours = 6
	}
	benchReq := SurfsharkBenchmarkRequest{
		ConnectionMode: creds.ConnectionMode,
		IranServerAddr: creds.IranServerAddr,
		SkipMTUSweep:   !cfg.adaptiveMTUEnabled(),
	}
	if cfg.adaptiveMTUEnabled() {
		benchReq.MTUs = []int{1280, 1320, 1360}
	}
	switch cfg.Scope {
	case "all":
		benchReq.ScanAllCountries = true
		benchReq.MaxServers = 16
	case "custom":
		benchReq.CountryCodes = cfg.CountryCodes
		benchReq.MaxServers = min(12, max(6, cfg.TopN*2))
	default:
		benchReq.CountryCodes = []string{"DE", "NL", "AT", "CH", "BE", "FR", "LU", "IT"}
		benchReq.MaxServers = 9
	}
	bench, err := s.RunBenchmark(benchReq)
	if err != nil {
		return nil, err
	}
	// Reserve keys currently used by active Ad-Free YouTube outbounds so main rotation never collides.
	reservedYTKeys := make(map[string]bool)
	if tpl, tErr := s.GetXrayConfigTemplate(); tErr == nil && strings.TrimSpace(tpl) != "" {
		var cur struct {
			Outbounds []struct {
				Tag      string `json:"tag"`
				Protocol string `json:"protocol"`
				Settings struct {
					SecretKey string `json:"secretKey"`
				} `json:"settings"`
			} `json:"outbounds"`
		}
		if json.Unmarshal([]byte(tpl), &cur) == nil {
			for _, ob := range cur.Outbounds {
				if ob.Protocol == "wireguard" && isYouTubeAdFreeOutboundTag(ob.Tag) && strings.TrimSpace(ob.Settings.SecretKey) != "" {
					reservedYTKeys[strings.TrimSpace(ob.Settings.SecretKey)] = true
				}
			}
		}
	}
	poolLen := len(creds.KeyPool())
	availMainKeys := max(1, poolLen-len(reservedYTKeys))
	effectiveTopN := min(cfg.TopN, availMainKeys)
	minPing, maxPing, maxJitter := cfg.effectivePingBounds()

	sortStable := func(list []SurfsharkServerBenchResult) {
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].JitterMs != list[j].JitterMs {
				return list[i].JitterMs < list[j].JitterMs
			}
			if list[i].PingMs != list[j].PingMs {
				return list[i].PingMs < list[j].PingMs
			}
			return list[i].Score > list[j].Score
		})
	}
	var tier1, tier2, tier3 []SurfsharkServerBenchResult
	for _, sr := range bench.ServerResults {
		if !sr.Success {
			continue
		}
		if sr.DeepProbed && (!sr.FragmentationOK || sr.DownloadMbps < 2.0) {
			continue
		}
		if sr.PingMs >= minPing && sr.PingMs <= maxPing && sr.JitterMs <= maxJitter {
			tier1 = append(tier1, sr)
		} else if sr.PingMs >= minPing && sr.PingMs <= maxPing && sr.JitterMs <= max(35, maxJitter+15) {
			tier2 = append(tier2, sr)
		} else if sr.PingMs <= 220 {
			tier3 = append(tier3, sr)
		}
	}
	sortStable(tier1)
	sortStable(tier2)
	sortStable(tier3)
	var winners []SurfsharkServerBenchResult
	seenWinner := map[string]bool{}
	for _, tier := range [][]SurfsharkServerBenchResult{tier1, tier2, tier3} {
		for _, sr := range tier {
			if len(winners) >= effectiveTopN {
				break
			}
			if seenWinner[sr.ConnectionName] {
				continue
			}
			seenWinner[sr.ConnectionName] = true
			winners = append(winners, sr)
		}
	}
	if len(winners) == 0 {
		for _, sr := range bench.ServerResults {
			if sr.Success {
				winners = append(winners, sr)
				if len(winners) >= effectiveTopN {
					break
				}
			}
		}
	}
	if len(winners) == 0 {
		return nil, common.NewError("auto-rotate benchmark found no reachable Surfshark clusters; keeping existing config")
	}
	primaryMTU := creds.RecommendedMTU
	if cfg.adaptiveMTUEnabled() && bench.RecommendedMTU >= 1280 && bench.RecommendedMTU <= surfsharkDefaultMTU {
		primaryMTU = bench.RecommendedMTU
		creds.RecommendedMTU = primaryMTU
	}
	if primaryMTU < 1280 || primaryMTU > surfsharkDefaultMTU {
		primaryMTU = surfsharkDefaultMTU
	}
	backupMTU := max(1280, primaryMTU-40)
	obs := make([]map[string]any, 0, len(winners))
	countries := make([]SurfsharkCountryTarget, 0, len(winners))
	tags := make([]string, 0, len(winners))
	wantState := make(map[string]string, len(winners))
	usedKeys := make(map[string]bool, len(reservedYTKeys)+len(winners))
	for k := range reservedYTKeys {
		usedKeys[k] = true
	}
	for i, w := range winners {
		tag := SanitizeSurfsharkTag(w.ConnectionName)
		cl := SurfsharkCluster{
			ConnectionName: w.ConnectionName,
			Country:        w.Country,
			CountryCode:    w.CountryCode,
			Location:       w.Location,
			PubKey:         w.PubKey,
			ResolvedIP:     w.ResolvedIP,
			Load:           w.Load,
		}
		obMTU := primaryMTU
		if cfg.adaptiveMTUEnabled() && i > 0 {
			obMTU = backupMTU
		}
		obCreds := *creds
		obCreds.PrivateKey, _ = AllocateUniqueKey(creds, usedKeys, "")
		obs = append(obs, BuildWireGuardOutbound(&obCreds, cl, tag, obMTU, 25, false))
		wantState[tag] = fmt.Sprintf("%d|%s", obMTU, obCreds.PrivateKey)
		countries = append(countries, SurfsharkCountryTarget{
			OutboundTag: tag,
			CountryCode: w.CountryCode,
			Country:     w.Location,
		})
		tags = append(tags, tag)
	}

	// Zero-disconnect No-Op Skip: if the exact same tags, MTUs, and keys are already active, avoid reloading Xray.
	alreadyIdentical := false
	if tpl, tErr := s.GetXrayConfigTemplate(); tErr == nil && strings.TrimSpace(tpl) != "" {
		var curCfg struct {
			Outbounds []struct {
				Tag      string `json:"tag"`
				Settings struct {
					MTU       int    `json:"mtu"`
					SecretKey string `json:"secretKey"`
				} `json:"settings"`
			} `json:"outbounds"`
		}
		if json.Unmarshal([]byte(tpl), &curCfg) == nil {
			matched := 0
			totalSS := 0
			for _, ob := range curCfg.Outbounds {
				if !strings.HasPrefix(ob.Tag, "surfshark-") {
					continue
				}
				totalSS++
				if want, ok := wantState[ob.Tag]; ok && want == fmt.Sprintf("%d|%s", ob.Settings.MTU, ob.Settings.SecretKey) {
					matched++
				}
			}
			alreadyIdentical = totalSS == len(wantState) && matched == len(wantState)
		}
	}

	targetIDs := cfg.effectiveTargetInboundIDs()
	if len(targetIDs) > 0 && !alreadyIdentical {
		appAware := true
		blockQuic := cfg.BlockQUIC
		_, err = s.SetupPerUserSmartRouting(SurfsharkPerUserRequest{
			Mode:                "clean_single",
			BaseInboundID:       targetIDs[0],
			BaseInboundIDs:      targetIDs,
			Countries:           countries,
			Outbounds:           obs,
			CreateSubBalancer:   false,
			AppAwareObservatory: &appAware,
			BlockQUIC:           &blockQuic,
			PruneStaleSurfshark: true,
		})
		if err != nil {
			return nil, err
		}
	}

	best := winners[0]
	usedKeyCount := min(len(tags), availMainKeys)
	prefix := "Top"
	if alreadyIdentical {
		prefix = "Optimal (zero reload) — Top"
	}
	summary := fmt.Sprintf("%s %d active (%d keys, %d-%dms, MTU %d/%d — #1: %s %s %dms, jitter %dms, %.1f Mbps)", prefix, len(tags), usedKeyCount, minPing, maxPing, primaryMTU, backupMTU, best.CountryCode, best.Location, best.PingMs, best.JitterMs, best.DownloadMbps)
	if best.IranPingMs > 0 {
		summary = fmt.Sprintf("%s %d active (%d keys, %d-%dms, MTU %d/%d — #1: %s %s Iran %dms, Global %dms, %.1f Mbps)", prefix, len(tags), usedKeyCount, minPing, maxPing, primaryMTU, backupMTU, best.CountryCode, best.Location, best.IranPingMs, best.PingMs, best.DownloadMbps)
	}
	creds.AutoRotate.LastRotateAt = time.Now().Unix()
	creds.AutoRotate.LastRotateSummary = summary
	creds.AutoRotate.LastRotateTags = tags
	creds.KeyAudit = nil
	if raw, mErr := json.Marshal(creds); mErr == nil {
		_ = s.SetSurfshark(string(raw))
	}
	return &creds.AutoRotate, nil
}

// fetchLiveSurfsharkObservatory reads Xray's live /debug/vars observatory map
// for all surfshark-* outbounds.
func fetchLiveSurfsharkObservatory(tmpl string) map[string]service.ObsTagSnapshot {
	if strings.TrimSpace(tmpl) == "" {
		return nil
	}
	var parsed struct {
		Metrics *struct {
			Listen string `json:"listen"`
		} `json:"metrics"`
	}
	if err := json.Unmarshal([]byte(tmpl), &parsed); err != nil || parsed.Metrics == nil {
		return nil
	}
	listen := strings.TrimSpace(parsed.Metrics.Listen)
	if listen == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://%s/debug/vars", listen), nil)
	if err != nil {
		return nil
	}
	client := &http.Client{Timeout: 1500 * time.Millisecond}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var payload struct {
		Observatory map[string]struct {
			Alive       bool   `json:"alive"`
			Delay       int64  `json:"delay"`
			OutboundTag string `json:"outbound_tag"`
		} `json:"observatory"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil
	}
	out := make(map[string]service.ObsTagSnapshot)
	for key, e := range payload.Observatory {
		tag := e.OutboundTag
		if tag == "" {
			tag = key
		}
		if !isSurfsharkManagedOutboundTag(tag) {
			continue
		}
		out[tag] = service.ObsTagSnapshot{
			Tag:   tag,
			Alive: e.Alive,
			Delay: e.Delay,
		}
	}
	return out
}

func guardOneStickyBalancer(
	xraySvc *service.XrayService,
	balTag string,
	obs map[string]service.ObsTagSnapshot,
	tagFilter func(string) bool,
	maxHealthyDelay int64,
	candidate *string,
	streak *int,
) (total int, alive int, dead int) {
	statuses, err := xraySvc.GetBalancersStatus([]string{balTag})
	if err != nil || len(statuses) == 0 || !statuses[0].Running {
		return 0, 0, 0
	}
	pinned := strings.TrimSpace(statuses[0].Override)

	var bestTag string
	var bestDelay int64
	filtered := make(map[string]service.ObsTagSnapshot)
	for tag, snap := range obs {
		if !tagFilter(tag) {
			continue
		}
		filtered[tag] = snap
		total++
		if !snap.Alive || snap.Delay <= 0 {
			dead++
			continue
		}
		alive++
		if bestTag == "" || snap.Delay < bestDelay {
			bestTag = tag
			bestDelay = snap.Delay
		}
	}
	if len(filtered) == 0 || bestTag == "" {
		if pinned != "" {
			_ = xraySvc.OverrideBalancer(balTag, "")
		}
		*candidate = ""
		*streak = 0
		return total, alive, dead
	}
	if pinned == "" {
		_ = xraySvc.OverrideBalancer(balTag, bestTag)
		*candidate = ""
		*streak = 0
		return total, alive, dead
	}
	pinnedSnap, ok := filtered[pinned]
	if !ok || !pinnedSnap.Alive || pinnedSnap.Delay <= 0 || pinnedSnap.Delay > maxHealthyDelay || (bestDelay < 60 && pinnedSnap.Delay > 115) {
		if bestTag != pinned {
			_ = xraySvc.OverrideBalancer(balTag, bestTag)
		}
		*candidate = ""
		*streak = 0
		return total, alive, dead
	}
	if bestTag != pinned && (pinnedSnap.Delay-bestDelay) >= 40 && float64(bestDelay) <= float64(pinnedSnap.Delay)*0.65 {
		if *candidate == bestTag {
			*streak++
		} else {
			*candidate = bestTag
			*streak = 1
		}
		if *streak >= 2 {
			_ = xraySvc.OverrideBalancer(balTag, bestTag)
			*candidate = ""
			*streak = 0
		}
		return total, alive, dead
	}
	*candidate = ""
	*streak = 0
	return total, alive, dead
}

// GuardStickyBalancer pins surfshark-auto and surfshark-yt-auto onto healthy low-latency
// outbounds with anti-flap hysteresis and triggers emergency rotation when most exits die.
func (s *SurfsharkService) GuardStickyBalancer() {
	xraySvc := &service.XrayService{}
	if !xraySvc.IsXrayRunning() {
		return
	}
	tmpl, err := s.GetXrayConfigTemplate()
	if err != nil {
		return
	}
	hasMain := strings.Contains(tmpl, "surfshark-auto")
	hasYT := strings.Contains(tmpl, surfsharkYouTubeBalancerTag)
	if !hasMain && !hasYT {
		return
	}
	obs := fetchLiveSurfsharkObservatory(tmpl)

	surfsharkGuardMu.Lock()
	var mainTotal, mainAlive, mainDead int
	if hasMain {
		mainTotal, mainAlive, mainDead = guardOneStickyBalancer(
			xraySvc,
			"surfshark-auto",
			obs,
			func(tag string) bool { return strings.HasPrefix(tag, "surfshark-") },
			190,
			&surfsharkDegradeCandidate,
			&surfsharkDegradeStreak,
		)
	}
	if hasYT {
		_, _, _ = guardOneStickyBalancer(
			xraySvc,
			surfsharkYouTubeBalancerTag,
			obs,
			isYouTubeAdFreeOutboundTag,
			220,
			&surfsharkYTDegradeCandidate,
			&surfsharkYTDegradeStreak,
		)
	}
	triggerEmergency := false
	if hasMain && mainTotal > 0 && (mainAlive == 0 || (mainTotal >= 2 && mainDead*2 >= mainTotal)) {
		surfsharkDeadPoolStreak++
		if surfsharkDeadPoolStreak >= 18 && time.Since(surfsharkLastEmergencyRotateAt) >= 15*time.Minute {
			surfsharkDeadPoolStreak = 0
			surfsharkLastEmergencyRotateAt = time.Now()
			triggerEmergency = true
		}
	} else {
		surfsharkDeadPoolStreak = 0
	}
	surfsharkGuardMu.Unlock()

	if triggerEmergency {
		if creds, cErr := s.GetData(); cErr == nil && creds != nil && creds.HasKey && creds.AutoRotate.Enabled {
			go func() {
				_, _ = s.RunAutoRotate()
			}()
		}
	}
}

// CheckAndRunScheduledRotate runs Autopilot rotation only when due AND the
// active Surfshark pool is degraded (health-gated to prevent unnecessary storms).
func (s *SurfsharkService) CheckAndRunScheduledRotate() {
	creds, err := s.GetData()
	if err != nil || !creds.HasKey || !creds.AutoRotate.Enabled || creds.AutoRotate.IntervalHours < 1 {
		return
	}
	now := time.Now().Unix()
	intervalSec := int64(creds.AutoRotate.IntervalHours) * 3600
	if creds.AutoRotate.LastRotateAt > 0 && now-creds.AutoRotate.LastRotateAt < intervalSec {
		return
	}
	if creds.AutoRotate.LastRotateAt > 0 && !creds.AutoRotate.adaptiveMTUEnabled() {
		tmpl, _ := s.GetXrayConfigTemplate()
		obs := fetchLiveSurfsharkObservatory(tmpl)
		total := len(obs)
		aliveCount := 0
		var bestTag string
		var bestDelay int64
		for tag, snap := range obs {
			if snap.Alive && snap.Delay > 0 {
				aliveCount++
				if bestTag == "" || snap.Delay < bestDelay {
					bestTag = tag
					bestDelay = snap.Delay
				}
			}
		}
		if aliveCount >= 2 && bestDelay > 0 && bestDelay <= 85 {
			creds.AutoRotate.LastRotateAt = now
			creds.AutoRotate.LastRotateSummary = fmt.Sprintf("Healthy — skipped benchmark (%s at %dms, %d/%d alive)", bestTag, bestDelay, aliveCount, total)
			if raw, mErr := json.Marshal(creds); mErr == nil {
				_ = s.SetSurfshark(string(raw))
			}
			return
		}
	}
	_, _ = s.RunAutoRotate()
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
		ResolveDirectIP:    true,
		RecommendedMTU:     surfsharkDefaultMTU,
		KernelTunSupported: !xray.KernelTunBlocked(),
		AutoRotate: SurfsharkAutoRotateConfig{
			IntervalHours: 6,
			TopN:          3,
			Scope:         "nearby",
			MinPingMs:     30,
			MaxPingMs:     190,
			MaxJitterMs:   20,
			BlockQUIC:     true,
		},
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
			if creds.AutoRotate.MinPingMs <= 0 {
				creds.AutoRotate.MinPingMs = 30
			}
			if creds.AutoRotate.MaxPingMs <= 0 {
				creds.AutoRotate.MaxPingMs = 190
			}
			if creds.AutoRotate.MaxJitterMs <= 0 {
				creds.AutoRotate.MaxJitterMs = 20
			}
		}
	}
	creds.KernelTunSupported = !xray.KernelTunBlocked()
	creds.IKEv2.HasCustomCA = strings.TrimSpace(creds.IKEv2.CustomCACert) != ""
	if tpl, tErr := s.GetXrayConfigTemplate(); tErr == nil {
		creds.KeyAudit = AuditKeyUsage(creds, tpl)
	}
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

	fetchClusters := func(directIP string) ([]byte, error) {
		cl := surfsharkHTTPClient
		if directIP != "" {
			dialer := &net.Dialer{Timeout: 8 * time.Second}
			tr := &http.Transport{
				TLSClientConfig: &tls.Config{ServerName: "api.surfshark.com"},
				DialContext: func(c context.Context, network, _ string) (net.Conn, error) {
					return dialer.DialContext(c, network, net.JoinHostPort(directIP, "443"))
				},
			}
			defer tr.CloseIdleConnections()
			cl = &http.Client{Transport: tr, Timeout: 15 * time.Second}
		}
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, surfsharkAPIBase+"/v4/server/clusters/generic", nil)
		if err != nil {
			return nil, err
		}
		resp, err := cl.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, common.NewErrorf("Surfshark API error: %s", resp.Status)
		}
		return io.ReadAll(io.LimitReader(resp.Body, maxResponseSize))
	}

	var body []byte
	var err error
	creds, _ := s.GetData()
	isProdAPI := strings.HasPrefix(surfsharkAPIBase, "https://api.surfshark.com")
	if isProdAPI && creds != nil && creds.ResolveDirectIP {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		apiIP, dErr := ResolveSurfsharkHostIP(ctx, "api.surfshark.com")
		cancel()
		if dErr == nil && apiIP != "" {
			body, err = fetchClusters(apiIP)
		}
		if len(body) == 0 {
			body, err = fetchClusters("")
		}
	} else {
		body, err = fetchClusters("")
		if err != nil && isProdAPI {
			// Auto-fallback to encrypted DoH when OS DNS is poisoned (e.g. Iran server).
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			apiIP, dErr := ResolveSurfsharkHostIP(ctx, "api.surfshark.com")
			cancel()
			if dErr == nil && apiIP != "" {
				body, err = fetchClusters(apiIP)
			}
		}
	}
	if (err != nil || len(body) == 0) && isProdAPI && len(surfsharkEmbeddedClustersJSON) > 0 {
		body = surfsharkEmbeddedClustersJSON
		err = nil
	}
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
		ResolvedIP     string   `json:"resolvedIp"`
		Load           int      `json:"load"`
		Tags           []string `json:"tags"`
		FlagURL        string   `json:"flagUrl"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}

	embeddedIPs := surfsharkEmbeddedIPs()
	clusters := make([]SurfsharkCluster, 0, len(raw))
	for _, r := range raw {
		if strings.TrimSpace(r.ConnectionName) == "" || strings.TrimSpace(r.PubKey) == "" {
			continue
		}
		resIP := strings.TrimSpace(r.ResolvedIP)
		if resIP == "" {
			resIP = embeddedIPs[strings.ToLower(strings.TrimSpace(r.ConnectionName))]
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
			ResolvedIP:     resIP,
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
	endpointHost := strings.TrimSpace(cluster.ResolvedIP)
	if endpointHost == "" {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		if ip, err := ResolveSurfsharkHostIP(ctx, cluster.ConnectionName); err == nil && ip != "" {
			endpointHost = ip
		}
		cancel()
	}
	if endpointHost == "" {
		endpointHost = surfsharkEmbeddedIPs()[strings.ToLower(strings.TrimSpace(cluster.ConnectionName))]
	}
	if endpointHost == "" {
		endpointHost = cluster.ConnectionName
	}
	return map[string]any{
		"tag":      tag,
		"protocol": "wireguard",
		"streamSettings": map[string]any{
			"sockopt": map[string]any{
				"domainStrategy": "UseIPv4",
			},
		},
		"settings": map[string]any{
			"secretKey":   creds.PrivateKey,
			"address":     []string{normalizeSurfsharkAddress(creds.Address)},
			"mtu":         mtu,
			"noKernelTun": noKernelTun,
			"peers": []map[string]any{
				{
					"endpoint":   fmt.Sprintf("%s:%d", endpointHost, surfsharkDefaultPort),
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
		pickedConn := make(map[string]bool)
		seenCountry := make(map[string]bool)

		// Pass 0: Prioritize Tier-1 IXP hubs in requested countries (sorted by priority).
		var hubs []SurfsharkCluster
		for _, c := range all {
			if want[strings.ToUpper(c.CountryCode)] {
				if _, isHub := surfsharkPrimaryHubs[strings.ToLower(c.ConnectionName)]; isHub {
					hubs = append(hubs, c)
				}
			}
		}
		sort.SliceStable(hubs, func(i, j int) bool {
			return surfsharkPrimaryHubs[strings.ToLower(hubs[i].ConnectionName)] < surfsharkPrimaryHubs[strings.ToLower(hubs[j].ConnectionName)]
		})
		for _, c := range hubs {
			if len(picked) >= maxN {
				break
			}
			cn := strings.ToLower(c.ConnectionName)
			if pickedConn[cn] {
				continue
			}
			if seenCountry[c.CountryCode] && maxN < 8 {
				continue
			}
			pickedConn[cn] = true
			seenCountry[c.CountryCode] = true
			picked = append(picked, c)
		}

		// Pass 1: Ensure at least 1 lowest-load cluster for any remaining requested country.
		for _, c := range all {
			if len(picked) >= maxN {
				break
			}
			cc := strings.ToUpper(c.CountryCode)
			cn := strings.ToLower(c.ConnectionName)
			if want[cc] && !seenCountry[cc] && !pickedConn[cn] {
				pickedConn[cn] = true
				seenCountry[cc] = true
				picked = append(picked, c)
			}
		}

		// Pass 2: Fill any remaining slots with matching clusters.
		for _, c := range all {
			if len(picked) >= maxN {
				break
			}
			cn := strings.ToLower(c.ConnectionName)
			if want[strings.ToUpper(c.CountryCode)] && !pickedConn[cn] {
				pickedConn[cn] = true
				picked = append(picked, c)
			}
		}
		if len(picked) > 0 {
			return picked
		}
	}

	preferred := []string{"DE", "NL", "AT", "FR", "CH", "BE", "IT", "TR", "BG", "AE"}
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

func estimatePhonePingMs(r SurfsharkServerBenchResult, mode string, isIranServer bool) int64 {
	if !r.Success || r.PingMs <= 0 {
		return 0
	}
	if r.IranPingMs > 0 {
		return r.IranPingMs + 25
	}
	if isIranServer {
		return r.PingMs + surfsharkEstPhoneOverheadIranServer
	}
	if strings.EqualFold(strings.TrimSpace(mode), "direct") {
		return r.PingMs + surfsharkEstPhoneOverheadDirect
	}
	return r.PingMs + surfsharkEstPhoneOverheadTunneled
}

func computeServerScore(r SurfsharkServerBenchResult, hasIranTarget bool) float64 {
	if !r.Success {
		return 0
	}
	score := 20.0
	if hasIranTarget && r.IranPingMs > 0 {
		score += math.Max(0, 40.0-float64(r.IranPingMs)*0.32)
		if r.PingMs > 0 {
			score += math.Max(0, 25.0-float64(r.PingMs)*0.22)
		}
		if r.DownloadMbps > 0 {
			score += math.Min(10.0, r.DownloadMbps*0.15)
		}
	} else {
		if r.PingMs > 0 {
			score += math.Max(0, 50.0-float64(r.PingMs)*0.45)
		}
		if r.DownloadMbps > 0 {
			score += math.Min(20.0, r.DownloadMbps*0.30)
		}
	}
	if r.DeepProbed && (!r.FragmentationOK || r.DownloadMbps < 1.0) {
		score -= 35.0
	}
	if r.FragmentationOK {
		score += 5.0
	}
	if r.Load > 0 {
		score += math.Max(0, 5.0-float64(r.Load)/20.0)
	}
	if r.JitterMs <= 15 {
		score += 4.0
	} else if r.JitterMs > 25 {
		score -= math.Min(22.0, float64(r.JitterMs-25)*0.45)
	}
	if r.Packet64KMs > 150 {
		score -= math.Min(15.0, float64(r.Packet64KMs-150)/18.0)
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

// measureIranRTT measures real 1-RTT latency through the Surfshark proxy client
// to the user's Iran server IP/host without triggering nginx-pro SNI forwarding
// (no www.speedtest.net SNI) and without counting stacked TCP+TLS cold handshakes.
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
			fmt.Sprintf("http://%s:80/", host),
			fmt.Sprintf("https://%s:%s/", host, port),
			fmt.Sprintf("https://%s:443/", host),
		}
	} else {
		urls = []string{
			fmt.Sprintf("http://%s:80/", host),
			fmt.Sprintf("https://%s:443/", host),
		}
	}
	var best int64
	for _, u := range urls {
		isHTTPS := strings.HasPrefix(u, "https://")
		var tlsDoneAt, firstByteAt time.Time
		trace := &httptrace.ClientTrace{
			TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
				if err == nil {
					tlsDoneAt = time.Now()
				}
			},
			GotFirstResponseByte: func() {
				if firstByteAt.IsZero() {
					firstByteAt = time.Now()
				}
			},
		}
		ctx, cancel := context.WithTimeout(httptrace.WithClientTrace(context.Background(), trace), 3500*time.Millisecond)
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, u, nil)
		if err != nil {
			cancel()
			continue
		}
		start := time.Now()
		resp, err := probeClient.Do(req)
		coldMs := max(time.Since(start).Milliseconds(), 1)
		if resp != nil && resp.Body != nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
		}
		cancel()
		if err != nil {
			continue
		}
		var cand int64
		if isHTTPS && !tlsDoneAt.IsZero() && !firstByteAt.IsZero() {
			if postTLS := firstByteAt.Sub(tlsDoneAt).Milliseconds(); postTLS >= 5 {
				cand = postTLS
			}
		}
		if cand == 0 {
			if isHTTPS {
				cand = max(coldMs/3, 5)
			} else {
				cand = max(coldMs/2, 5)
			}
		}
		// Optional warm follow-up HEAD request over keep-alive socket for exact 1-RTT.
		ctx2, cancel2 := context.WithTimeout(context.Background(), 2500*time.Millisecond)
		if req2, rErr := http.NewRequestWithContext(ctx2, http.MethodHead, u, nil); rErr == nil {
			s2 := time.Now()
			resp2, e2 := probeClient.Do(req2)
			warmMs := max(time.Since(s2).Milliseconds(), 1)
			if resp2 != nil && resp2.Body != nil {
				_, _ = io.Copy(io.Discard, io.LimitReader(resp2.Body, 4096))
				_ = resp2.Body.Close()
			}
			if e2 == nil && warmMs >= 5 && warmMs < cand {
				cand = warmMs
			}
		}
		cancel2()
		if cand >= 8 && (best == 0 || cand < best) {
			best = cand
		}
		if best > 0 && best < 180 {
			return best
		}
	}
	return best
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

// measureWarmPing warms up the HTTP keep-alive connection and returns the steady-state
// warm RTT (minimum of warm samples) and jitter, avoiding cold WireGuard/TLS handshake noise.
func measureWarmPing(client *http.Client, warmSamples int) (warmMs int64, jitterMs int64, err error) {
	_, coldMs, e := probeGetBytes(client, "https://www.google.com/generate_204", 4*time.Second)
	if e != nil {
		return 0, 0, e
	}
	var samples []int64
	for range warmSamples {
		_, ms, we := probeGetBytes(client, "https://www.google.com/generate_204", 3*time.Second)
		if we == nil {
			samples = append(samples, ms)
		}
	}
	if len(samples) == 0 {
		return coldMs, 0, nil
	}
	minPing, maxPing := samples[0], samples[0]
	for _, s := range samples {
		if s < minPing {
			minPing = s
		}
		if s > maxPing {
			maxPing = s
		}
	}
	return minPing, maxPing - minPing, nil
}

func measureMultiPacket(client *http.Client) (pingMs, jitterMs, p4kMs, p64kMs int64, fragOK bool, mbps float64, err error) {
	// 1. Warmed Small Packet (64B / HTTP 204): 1 cold + 2 warm samples for steady-state RTT + jitter
	pingMs, jitterMs, err = measureWarmPing(client, 2)
	if err != nil {
		return 0, 0, 0, 0, false, 0, errors.New("small packet (64B) probe failed")
	}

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
	useDirectIP := true
	if req.ResolveDirectIP != nil && !*req.ResolveDirectIP {
		useDirectIP = false
	}
	if useDirectIP {
		names := make([]string, len(candidates))
		for i, c := range candidates {
			names[i] = c.ConnectionName
		}
		ipMap := ResolveSurfsharkHostsMap(names)
		for i := range candidates {
			candidates[i].ResolvedIP = ipMap[candidates[i].ConnectionName]
		}
	}
	serverResults := make([]SurfsharkServerBenchResult, len(candidates))

	// Run in chunks so large/all-country sweeps never overload Xray or rate-limit a single WireGuard key.
	chunkSize := surfsharkBenchChunkSize
	chunkPause := 350 * time.Millisecond
	if len(creds.KeyPool()) <= 1 {
		chunkSize = 2
		chunkPause = 450 * time.Millisecond
	}
	fastOnly := len(candidates) > 12
	for start := 0; start < len(candidates); start += chunkSize {
		if start > 0 {
			time.Sleep(chunkPause)
		}
		end := min(start+chunkSize, len(candidates))
		chunk := candidates[start:end]
		outbounds := make([]map[string]any, 0, len(chunk))
		for i, c := range chunk {
			obCreds := *creds
			obCreds.PrivateKey = creds.PrivateKeyForIndex(start + i)
			outbounds = append(outbounds, BuildWireGuardOutbound(&obCreds, c, fmt.Sprintf("ss-bench-%d", start+i), baseMTU, 25, false))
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
						ResolvedIP:     cl.ResolvedIP,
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
						ms, jitter, e := measureWarmPing(client, 1)
						if e != nil {
							res.Error = e.Error()
						} else {
							res.Success = true
							res.PingMs = ms
							res.JitterMs = jitter
							if hasIranTarget {
								res.IranPingMs = measureIranRTT(client, iranAddr)
							}
							res.EstimatedPhonePingMs = estimatePhonePingMs(res, mode, useDirectIP)
							res.ZeroJitter = res.JitterMs <= 25
							res.Score = computeServerScore(res, hasIranTarget)
						}
					} else {
						ping, jitter, p4k, p64k, fragOK, mbps, e := measureMultiPacket(client)
						if e != nil {
							res.Error = e.Error()
						} else if !fragOK || mbps < 2.0 {
							res.Error = "insufficient throughput (<2 Mbps) or packet fragmentation"
						} else {
							res.Success = true
							res.PingMs = ping
							res.JitterMs = jitter
							res.Packet4KMs = p4k
							res.Packet64KMs = p64k
							res.FragmentationOK = fragOK
							res.DownloadMbps = mbps
							res.DeepProbed = true
							if hasIranTarget {
								res.IranPingMs = measureIranRTT(client, iranAddr)
							}
							res.EstimatedPhonePingMs = estimatePhonePingMs(res, mode, useDirectIP)
							res.ZeroJitter = res.JitterMs <= 25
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

	// Phase 2 for large/all-country sweeps: run deep multi-packet + Mbps speed test on Top 6 winners.
	if fastOnly {
		topCount := 0
		for i := range serverResults {
			if serverResults[i].Success && topCount < 6 {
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
					ResolvedIP:     sr.ResolvedIP,
					Load:           sr.Load,
				}
				obCreds := *creds
				obCreds.PrivateKey = creds.PrivateKeyForIndex(i)
				topObs = append(topObs, BuildWireGuardOutbound(&obCreds, cl, fmt.Sprintf("ss-deep-%d", i), baseMTU, 25, false))
			}
			_ = surfsharkBatchRunner(topObs, nil, nil, 8*time.Second, func(clients map[string]*http.Client) error {
				var wg sync.WaitGroup
				sem := make(chan struct{}, 2)
				for i := range topCount {
					tag := fmt.Sprintf("ss-deep-%d", i)
					wg.Add(1)
					go func(idx int, t string) {
						defer wg.Done()
						sem <- struct{}{}
						defer func() { <-sem }()
						client := clients[t]
						if client == nil {
							return
						}
						ping, jitter, p4k, p64k, fragOK, mbps, e := measureMultiPacket(client)
						if e == nil && fragOK && mbps >= 2.0 {
							serverResults[idx].PingMs = ping
							serverResults[idx].JitterMs = jitter
							serverResults[idx].Packet4KMs = p4k
							serverResults[idx].Packet64KMs = p64k
							serverResults[idx].FragmentationOK = fragOK
							serverResults[idx].DownloadMbps = mbps
							serverResults[idx].DeepProbed = true
							serverResults[idx].EstimatedPhonePingMs = estimatePhonePingMs(serverResults[idx], mode, useDirectIP)
							serverResults[idx].ZeroJitter = serverResults[idx].JitterMs <= 25
							serverResults[idx].Score = computeServerScore(serverResults[idx], hasIranTarget)
						} else {
							serverResults[idx].Success = false
							if e != nil {
								serverResults[idx].Error = e.Error()
							} else {
								serverResults[idx].Error = "insufficient throughput (<2 Mbps) or packet fragmentation"
							}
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

	// Skip Stage B MTU sweep when requested (e.g., fast Autopilot rotations).
	if req.SkipMTUSweep {
		return resp, nil
	}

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
		ResolvedIP:     best.ResolvedIP,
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

func ensureCleanSurfsharkDNS(cfg map[string]any) {
	needDNS := false
	dnsMap, ok := cfg["dns"].(map[string]any)
	if !ok || dnsMap == nil {
		needDNS = true
	} else {
		switch s := dnsMap["servers"].(type) {
		case []any:
			needDNS = len(s) == 0
		case []string:
			needDNS = len(s) == 0
		default:
			needDNS = true
		}
	}
	if needDNS {
		cfg["dns"] = map[string]any{
			"servers": []string{
				"https+local://94.140.14.14/dns-query",
				"https+local://9.9.9.9/dns-query",
				"https+local://1.1.1.1/dns-query",
				"https+local://8.8.8.8/dns-query",
			},
			"queryStrategy": "UseIPv4",
		}
	}
}

func isSurfsharkUnsafeClonePort(port int) bool {
	switch port {
	case 2052, 2082, 2086, 2095, 8080, 8880:
		return true
	default:
		return false
	}
}

func SetupPerUserDefaultMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "single_port":
		return "single_port"
	case "clone":
		return "clone"
	case "bind":
		return "bind"
	default:
		return "clean_single"
	}
}

func ensureInboundAntiTimeout(base *model.Inbound) {
	if base == nil || base.Id <= 0 {
		return
	}
	db := database.GetDB()
	sniffJSON := `{"enabled":true,"destOverride":["http","tls","quic","fakedns"],"metadataOnly":false,"routeOnly":false}`
	if strings.TrimSpace(base.Sniffing) != sniffJSON {
		_ = db.Model(base).Update("sniffing", sniffJSON).Error
	}
	var ss map[string]any
	if err := json.Unmarshal([]byte(base.StreamSettings), &ss); err != nil || ss == nil {
		return
	}
	sockopt, _ := ss["sockopt"].(map[string]any)
	if sockopt == nil {
		sockopt = map[string]any{}
	}
	changed := false
	if v, ok := sockopt["tcpKeepAliveIdle"].(float64); !ok || v != 60 {
		sockopt["tcpKeepAliveIdle"] = float64(60)
		changed = true
	}
	if v, ok := sockopt["tcpKeepAliveInterval"].(float64); !ok || v != 15 {
		sockopt["tcpKeepAliveInterval"] = float64(15)
		changed = true
	}
	if v, ok := sockopt["tcpNoDelay"].(bool); !ok || !v {
		sockopt["tcpNoDelay"] = true
		changed = true
	}
	if v, ok := sockopt["tcpMaxSeg"].(float64); !ok || v != 1280 {
		sockopt["tcpMaxSeg"] = float64(1280)
		changed = true
	}
	if v, ok := sockopt["tcpcongestion"].(string); !ok || v != "bbr" {
		sockopt["tcpcongestion"] = "bbr"
		changed = true
	}
	if changed {
		ss["sockopt"] = sockopt
		if raw, err := json.Marshal(ss); err == nil {
			_ = db.Model(base).Update("stream_settings", string(raw)).Error
		}
	}
}

func vlessRouteForIndex(i int) string {
	// Keep route IDs in 101..999 so they never collide with UUIDv4's 0x4000..0x4fff (16384..20479).
	return strconv.Itoa(101 + i)
}

// SetupPerUserSmartRouting provisions single-port vlessRoute hosts (default) or
// per-country inbound routes (clone/bind), configures App-Aware burstObservatory
// (Instagram + Google 3x burst / leastLoad), optionally blocks QUIC (UDP:443),
// and upserts a client-side leastPing SubBalancer.
func (s *SurfsharkService) SetupPerUserSmartRouting(req SurfsharkPerUserRequest) (*SurfsharkPerUserResult, error) {
	if len(req.Countries) == 0 {
		return nil, common.NewError("at least one country outbound target is required")
	}
	mode := SetupPerUserDefaultMode(req.Mode)
	appAware := req.AppAwareObservatory == nil || *req.AppAwareObservatory
	blockQuic := req.BlockQUIC == nil || *req.BlockQUIC

	db := database.GetDB()
	inboundIDs := make([]int, 0, len(req.Countries))
	inboundTags := make([]string, 0, len(req.Countries))
	routes := make([]map[string]any, 0, len(req.Countries))
	outTags := make([]string, 0, len(req.Countries))
	seenOutTags := map[string]bool{}
	for _, tgt := range req.Countries {
		ot := strings.TrimSpace(tgt.OutboundTag)
		if ot != "" && !seenOutTags[ot] {
			seenOutTags[ot] = true
			outTags = append(outTags, ot)
		}
	}
	singlePortHosts := 0

	switch mode {
	case "clean_single":
		targetIDs := req.effectiveBaseInboundIDs()
		if len(targetIDs) == 0 {
			return nil, common.NewError("baseInboundId or baseInboundIds is required in clean_single mode")
		}
		sbSvc := &service.SubBalancerService{}
		if list, err := sbSvc.List(); err == nil {
			for _, item := range list {
				if strings.Contains(item.Remark, "Surfshark") {
					_ = sbSvc.Delete(item.Id)
				}
			}
		}
		for _, id := range targetIDs {
			var base model.Inbound
			if err := db.First(&base, id).Error; err != nil {
				return nil, common.NewErrorf("base inbound %d not found: %v", id, err)
			}
			ensureInboundAntiTimeout(&base)
			_ = db.Where("inbound_id = ? AND group_id LIKE ?", base.Id, "ss-smart-%").Delete(&model.Host{}).Error
			inboundIDs = append(inboundIDs, base.Id)
			inboundTags = append(inboundTags, base.Tag)
		}

	case "single_port":
		if req.BaseInboundID <= 0 {
			return nil, common.NewError("baseInboundId is required in single_port mode")
		}
		var base model.Inbound
		if err := db.First(&base, req.BaseInboundID).Error; err != nil {
			return nil, common.NewErrorf("base inbound %d not found: %v", req.BaseInboundID, err)
		}
		if base.Protocol != model.VLESS {
			return nil, common.NewError("single_port vlessRoute mode requires a VLESS base inbound; use clone/bind for other protocols")
		}

		// Enable anti-stall sniffing and TCP keepalive sockopt (idempotent for hot-apply).
		ensureInboundAntiTimeout(&base)

		// Replace only our managed ss-smart-* override hosts; preserve any custom user hosts.
		_ = db.Where("inbound_id = ? AND group_id LIKE ?", base.Id, "ss-smart-%").Delete(&model.Host{}).Error

		hosts := make([]model.Host, 0, len(req.Countries)+1)
		hosts = append(hosts, model.Host{
			GroupId:     "ss-smart-0",
			InboundId:   base.Id,
			SortOrder:   1,
			Remark:      "Auto-Best",
			Security:    "same",
			Tags:        []string{"surfshark-smart"},
			RandomCount: 1,
		})
		for i, tgt := range req.Countries {
			outTag := strings.TrimSpace(tgt.OutboundTag)
			if outTag == "" {
				continue
			}
			label := strings.TrimSpace(tgt.Country)
			if label == "" {
				label = strings.ToUpper(strings.TrimSpace(tgt.CountryCode))
			}
			if label == "" {
				label = outTag
			}
			routeNum := vlessRouteForIndex(i)
			var excl []string
			if req.HideCountriesInRawSub {
				excl = []string{"raw"}
			}
			hosts = append(hosts, model.Host{
				GroupId:             fmt.Sprintf("ss-smart-%d", i+1),
				InboundId:           base.Id,
				SortOrder:           i + 2,
				Remark:              label,
				Security:            "same",
				VlessRoute:          routeNum,
				ExcludeFromSubTypes: excl,
				Tags:                []string{"surfshark-smart"},
				RandomCount:         1,
			})
			routes = append(routes, map[string]any{
				"type":        "field",
				"inboundTag":  []string{base.Tag},
				"vlessRoute":  routeNum,
				"outboundTag": outTag,
			})
		}
		if err := db.Create(&hosts).Error; err != nil {
			return nil, fmt.Errorf("failed to create single-port hosts: %w", err)
		}
		singlePortHosts = len(hosts)
		inboundIDs = []int{base.Id}
		inboundTags = []string{base.Tag}

	case "bind":
		for _, tgt := range req.Countries {
			if tgt.InboundID <= 0 || strings.TrimSpace(tgt.OutboundTag) == "" {
				return nil, common.NewError("each bound country target requires inboundId and outboundTag")
			}
			var ib model.Inbound
			if err := db.First(&ib, tgt.InboundID).Error; err != nil {
				return nil, common.NewErrorf("inbound %d not found: %v", tgt.InboundID, err)
			}
			ensureInboundAntiTimeout(&ib)
			inboundIDs = append(inboundIDs, ib.Id)
			inboundTags = append(inboundTags, ib.Tag)
			routes = append(routes, map[string]any{
				"type":        "field",
				"inboundTag":  []string{ib.Tag},
				"outboundTag": strings.TrimSpace(tgt.OutboundTag),
			})
		}
	default:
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
				if !usedPorts[nextPort] && !isSurfsharkUnsafeClonePort(nextPort) {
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
			ensureInboundAntiTimeout(&clone)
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

	// Update xrayTemplateConfig with outbounds, App-Aware burstObservatory, balancer & rules.
	tpl, err := s.GetXrayConfigTemplate()
	if err != nil {
		return nil, err
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(tpl), &cfg); err != nil {
		return nil, fmt.Errorf("invalid xray template: %w", err)
	}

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
	if (req.PruneStaleSurfshark || mode == "clean_single") && len(seenOutTags) > 0 {
		pruned := make([]any, 0, len(rawOutbounds))
		outIndexByTag = map[string]int{}
		for _, ro := range rawOutbounds {
			m, ok := ro.(map[string]any)
			if !ok {
				pruned = append(pruned, ro)
				continue
			}
			t, _ := m["tag"].(string)
			if strings.HasPrefix(t, "surfshark-") && !seenOutTags[t] {
				continue
			}
			if t != "" {
				outIndexByTag[t] = len(pruned)
			}
			pruned = append(pruned, ro)
		}
		rawOutbounds = pruned
	}
	cfg["outbounds"] = rawOutbounds

	for _, r := range routes {
		ot, _ := r["outboundTag"].(string)
		if _, exists := outIndexByTag[ot]; !exists {
			return nil, common.NewErrorf("outbound tag %q not found in Xray config; save outbounds first", ot)
		}
	}

	if creds, cErr := s.GetData(); cErr == nil && creds != nil && creds.ResolveDirectIP {
		ensureCleanSurfsharkDNS(cfg)
	}

	routing, _ := cfg["routing"].(map[string]any)
	if routing == nil {
		routing = map[string]any{}
		cfg["routing"] = routing
	}
	if ds, _ := routing["domainStrategy"].(string); strings.EqualFold(ds, "IPIfNonMatch") || strings.EqualFold(ds, "IPOnDemand") {
		routing["domainStrategy"] = "AsIs"
	}

	if appAware && len(outTags) > 0 {
		delete(cfg, "burstObservatory")
		cfg["observatory"] = map[string]any{
			"subjectSelector":   []string{"surfshark-", surfsharkYouTubeTagPrefix},
			"probeURL":          "https://www.google.com/generate_204",
			"probeInterval":     "15s",
			"enableConcurrency": true,
		}
		selector := outTags
		if req.PruneStaleSurfshark || mode == "clean_single" {
			selector = []string{"surfshark-"}
		}
		rawBal, _ := routing["balancers"].([]any)
		balEntry := map[string]any{
			"tag":         "surfshark-auto",
			"selector":    selector,
			"strategy":    map[string]any{"type": "leastPing"},
			"fallbackTag": outTags[0],
		}
		replaced := false
		for i, rb := range rawBal {
			if m, ok := rb.(map[string]any); ok {
				if t, _ := m["tag"].(string); t == "surfshark-auto" {
					rawBal[i] = balEntry
					replaced = true
					break
				}
			}
		}
		if !replaced {
			rawBal = append(rawBal, balEntry)
		}
		routing["balancers"] = rawBal
	}

	existingRules, _ := routing["rules"].([]any)
	newRuleInboundSet := map[string]bool{}
	for _, t := range inboundTags {
		newRuleInboundSet[t] = true
	}

	var apiRules []any
	var blockRules []any
	var ytRules []any
	var geoipPrivateRules []any
	var otherRules []any
	for _, er := range existingRules {
		m, ok := er.(map[string]any)
		if !ok {
			otherRules = append(otherRules, er)
			continue
		}
		if isYouTubeAdFreeRule(m) {
			ytRules = append(ytRules, er)
			continue
		}
		if tags, ok := m["inboundTag"].([]any); ok && len(tags) > 0 {
			if len(tags) == 1 {
				if ts, ok := tags[0].(string); ok && ts == "api" {
					apiRules = append(apiRules, er)
					continue
				}
			}
			matchesNewInbound := false
			for _, rawTag := range tags {
				if ts, ok := rawTag.(string); ok && newRuleInboundSet[ts] {
					matchesNewInbound = true
					break
				}
			}
			if matchesNewInbound {
				continue
			}
		}
		if netStr, _ := m["network"].(string); strings.EqualFold(netStr, "udp") {
			portStr := strings.TrimSpace(fmt.Sprint(m["port"]))
			if portStr == "443" || portStr == "443,853" {
				// Always re-emit the QUIC/DoT block right after apiRules (before surfshark-auto).
				continue
			}
		}
		if outStr, _ := m["outboundTag"].(string); outStr == "blocked" {
			if ips, ok := m["ip"].([]any); ok {
				hasGeoPrivate := false
				hasRFC1918 := false
				for _, v := range ips {
					if vs, _ := v.(string); strings.EqualFold(vs, "geoip:private") {
						hasGeoPrivate = true
						break
					} else if vs == "10.0.0.0/8" {
						hasRFC1918 = true
					}
				}
				if hasGeoPrivate {
					geoipPrivateRules = append(geoipPrivateRules, er)
					continue
				}
				if hasRFC1918 {
					continue
				}
			}
			blockRules = append(blockRules, er)
			continue
		}
		if netStr, _ := m["network"].(string); strings.EqualFold(netStr, "tcp,udp") {
			bt, _ := m["balancerTag"].(string)
			ot, _ := m["outboundTag"].(string)
			if bt == "surfshark-auto" || strings.HasPrefix(ot, "surfshark-") {
				continue
			}
		}
		otherRules = append(otherRules, er)
	}

	filtered := make([]any, 0, len(apiRules)+len(blockRules)+len(geoipPrivateRules)+len(routes)+len(otherRules)+5)
	filtered = append(filtered, apiRules...)
	if blockQuic {
		filtered = append(filtered, map[string]any{
			"type":        "field",
			"network":     "udp",
			"port":        "443,853",
			"outboundTag": "blocked",
		})
	}
	filtered = append(filtered, blockRules...)
	filtered = append(filtered, map[string]any{
		"type":        "field",
		"ip":          []string{"10.0.0.0/8", "127.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"},
		"outboundTag": "blocked",
	})
	if len(ytRules) > 0 {
		hasYTOut := false
		for tag := range outIndexByTag {
			if isYouTubeAdFreeOutboundTag(tag) {
				hasYTOut = true
				break
			}
		}
		if hasYTOut {
			filtered = append(filtered, ytRules...)
		}
	}
	for _, r := range routes {
		filtered = append(filtered, r)
	}
	if (mode == "single_port" || mode == "clean_single") && len(inboundTags) > 0 && len(outTags) > 0 {
		if appAware && len(outTags) >= 1 {
			filtered = append(filtered, map[string]any{
				"type":        "field",
				"inboundTag":  inboundTags,
				"balancerTag": "surfshark-auto",
			})
		} else {
			filtered = append(filtered, map[string]any{
				"type":        "field",
				"inboundTag":  inboundTags,
				"outboundTag": outTags[0],
			})
		}
	}
	filtered = append(filtered, otherRules...)
	if mode == "clean_single" && len(outTags) > 0 {
		if appAware && len(outTags) >= 1 {
			filtered = append(filtered, map[string]any{
				"type":        "field",
				"network":     "tcp,udp",
				"balancerTag": "surfshark-auto",
			})
		} else {
			filtered = append(filtered, map[string]any{
				"type":        "field",
				"network":     "tcp,udp",
				"outboundTag": outTags[0],
			})
		}
	}
	// Keep geoip:private below surfshark-auto so 198.18.0.0/15 FakeIP clients are never blackholed.
	filtered = append(filtered, geoipPrivateRules...)
	routing["rules"] = filtered

	updatedTpl, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := s.SaveXrayConfigTemplate(string(updatedTpl)); err != nil {
		return nil, err
	}
	service.InvalidateSubData()
	xraySvc := &service.XrayService{}
	if err := xraySvc.RestartXray(false); err != nil {
		xraySvc.SetToNeedRestart()
	}

	result := &SurfsharkPerUserResult{
		InboundIDs:      inboundIDs,
		InboundTags:     inboundTags,
		SinglePortHosts: singlePortHosts,
		RoutingRulesAdd: len(routes),
	}
	if creds, cErr := s.GetData(); cErr == nil && creds != nil {
		result.KeyConflicts = AuditKeyUsage(creds, string(updatedTpl)).Conflicts
	}

	if req.CreateSubBalancer && len(inboundIDs) > 0 {
		remark := strings.TrimSpace(req.BalancerRemark)
		if remark == "" {
			remark = "Smart Auto-Best (Surfshark)"
		}
		sbSvc := &service.SubBalancerService{}
		var existingSB *model.SubBalancer
		if list, listErr := sbSvc.List(); listErr == nil {
			for _, item := range list {
				if item.Remark == remark {
					existingSB = item
					break
				}
			}
		}
		enabledTrue := true
		if existingSB != nil {
			existingSB.Strategy = "leastPing"
			existingSB.InboundIds = inboundIDs
			existingSB.SortOrder = 1
			if sb, updErr := sbSvc.Update(existingSB.Id, existingSB, &enabledTrue); updErr == nil {
				result.SubBalancerID = sb.Id
				result.SubBalancerName = sb.Remark
			}
		} else if sb, cErr := sbSvc.Create(&model.SubBalancer{
			Remark:     remark,
			Strategy:   "leastPing",
			InboundIds: inboundIDs,
			Enabled:    true,
			SortOrder:  1,
		}); cErr == nil {
			result.SubBalancerID = sb.Id
			result.SubBalancerName = sb.Remark
		}
	}
	return result, nil
}

// SetupYouTubeAdFree manages dedicated Ad-Free YouTube Surfshark outbounds (ss-yt-*),
// a leastPing balancer (surfshark-yt-auto) when 2+ exits are active, and geosite:youtube routing.
func (s *SurfsharkService) SetupYouTubeAdFree(req SurfsharkYouTubeAdFreeRequest) (*SurfsharkYouTubeAdFreeConfig, error) {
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
		return nil, fmt.Errorf("invalid xray template: %w", err)
	}
	rawOutbounds, _ := cfg["outbounds"].([]any)
	routing, _ := cfg["routing"].(map[string]any)
	if routing == nil {
		routing = map[string]any{}
		cfg["routing"] = routing
	}
	if ds, _ := routing["domainStrategy"].(string); strings.EqualFold(ds, "IPIfNonMatch") || strings.EqualFold(ds, "IPOnDemand") {
		routing["domainStrategy"] = "AsIs"
	}
	existingRules, _ := routing["rules"].([]any)

	removeYTRules := func(rules []any) []any {
		out := make([]any, 0, len(rules))
		for _, er := range rules {
			if m, ok := er.(map[string]any); ok && isYouTubeAdFreeRule(m) {
				continue
			}
			out = append(out, er)
		}
		return out
	}
	removeYTBalancers := func(rawBal []any) []any {
		out := make([]any, 0, len(rawBal))
		for _, rb := range rawBal {
			if m, ok := rb.(map[string]any); ok {
				if t, _ := m["tag"].(string); t == surfsharkYouTubeBalancerTag {
					continue
				}
			}
			out = append(out, rb)
		}
		return out
	}
	stripYTOutbounds := func(obs []any) []any {
		pruned := make([]any, 0, len(obs))
		for _, ro := range obs {
			if m, ok := ro.(map[string]any); ok {
				if t, _ := m["tag"].(string); isYouTubeAdFreeOutboundTag(t) {
					continue
				}
			}
			pruned = append(pruned, ro)
		}
		return pruned
	}

	if !req.Enabled {
		cfg["outbounds"] = stripYTOutbounds(rawOutbounds)
		rawBal, _ := routing["balancers"].([]any)
		routing["balancers"] = removeYTBalancers(rawBal)
		routing["rules"] = removeYTRules(existingRules)
		updatedTpl, mErr := json.MarshalIndent(cfg, "", "  ")
		if mErr != nil {
			return nil, mErr
		}
		if err := s.SaveXrayConfigTemplate(string(updatedTpl)); err != nil {
			return nil, err
		}
		creds.YouTubeAdFree.Enabled = false
		creds.YouTubeAdFree.BalancerTag = ""
		creds.YouTubeAdFree.ActiveTags = nil
		creds.YouTubeAdFree.KeyConflictWarning = ""
		creds.YouTubeAdFree.UpdatedAt = time.Now().Unix()
		creds.KeyAudit = nil
		if raw, rErr := json.Marshal(creds); rErr == nil {
			_ = s.SetSurfshark(string(raw))
		}
		xraySvc := &service.XrayService{}
		if err := xraySvc.RestartXray(false); err != nil {
			xraySvc.SetToNeedRestart()
		}
		return &creds.YouTubeAdFree, nil
	}

	if !creds.HasKey {
		return nil, common.NewError("Please save your Surfshark WireGuard PrivateKey first")
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "outbound_only" {
		mode = "split"
	}
	codes := req.CountryCodes
	if len(codes) == 0 {
		codes = slices.Clone(surfsharkYouTubeAdFreeCountries)
	}
	maxLocs := req.MaxLocations
	if maxLocs <= 0 {
		maxLocs = 2
	}
	if maxLocs > 4 {
		maxLocs = 4
	}

	nonYTOutbounds := stripYTOutbounds(rawOutbounds)
	usedKeys := make(map[string]bool)
	for _, ro := range nonYTOutbounds {
		if m, ok := ro.(map[string]any); ok {
			if p, _ := m["protocol"].(string); p == "wireguard" {
				if st, ok := m["settings"].(map[string]any); ok {
					if sk, _ := st["secretKey"].(string); strings.TrimSpace(sk) != "" {
						usedKeys[strings.TrimSpace(sk)] = true
					}
				}
			}
		}
	}

	type ytWinner struct {
		cluster SurfsharkCluster
		pingMs  int64
		mbps    float64
	}
	var winners []ytWinner
	if cn := strings.TrimSpace(req.ConnectionName); cn != "" {
		clusters, cErr := s.GetClusters(false)
		if cErr != nil {
			return nil, cErr
		}
		found := false
		for _, cl := range clusters {
			if strings.EqualFold(cl.ConnectionName, cn) {
				if creds.ResolveDirectIP {
					ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
					if ip, dErr := ResolveSurfsharkHostIP(ctx, cl.ConnectionName); dErr == nil && ip != "" {
						cl.ResolvedIP = ip
					}
					cancel()
				}
				winners = append(winners, ytWinner{cluster: cl})
				found = true
				break
			}
		}
		if !found {
			return nil, common.NewErrorf("Surfshark cluster %q not found", cn)
		}
	} else {
		bench, bErr := s.RunBenchmark(SurfsharkBenchmarkRequest{
			CountryCodes:   codes,
			MaxServers:     max(4, len(codes)*2),
			SkipMTUSweep:   true,
			ConnectionMode: creds.ConnectionMode,
		})
		if bErr != nil {
			return nil, bErr
		}
		var preferred, fallback []ytWinner
		for _, b := range bench.ServerResults {
			if !b.Success {
				continue
			}
			w := ytWinner{
				cluster: SurfsharkCluster{
					ConnectionName: b.ConnectionName,
					Country:        b.Country,
					CountryCode:    b.CountryCode,
					Location:       b.Location,
					PubKey:         b.PubKey,
					ResolvedIP:     b.ResolvedIP,
					Load:           b.Load,
				},
				pingMs: b.PingMs,
				mbps:   b.DownloadMbps,
			}
			if b.PingMs <= 190 && b.JitterMs <= 25 {
				preferred = append(preferred, w)
			} else {
				fallback = append(fallback, w)
			}
		}
		for _, w := range append(preferred, fallback...) {
			winners = append(winners, w)
			if len(winners) >= maxLocs {
				break
			}
		}
		if len(winners) == 0 {
			return nil, common.NewError("no reachable Ad-Free YouTube Surfshark server found")
		}
	}

	mtu := creds.RecommendedMTU
	if mtu < 1280 || mtu > 1400 {
		mtu = defaultMTUForMode(creds.ConnectionMode)
	}
	if creds.ConnectionMode == "tunneled" && mtu > surfsharkDefaultMTU {
		mtu = surfsharkDefaultMTU
	}

	ytTags := make([]string, 0, len(winners))
	reusedCount := 0
	for _, w := range winners {
		tag := surfsharkYouTubeTagPrefix + strings.TrimPrefix(SanitizeSurfsharkTag(w.cluster.ConnectionName), "surfshark-")
		if len(winners) == 1 && strings.TrimSpace(req.ConnectionName) != "" {
			tag = surfsharkYouTubeAdFreeTag
		}
		obCreds := *creds
		var reused bool
		obCreds.PrivateKey, reused = AllocateUniqueKey(creds, usedKeys, "")
		if reused {
			reusedCount++
		}
		nonYTOutbounds = append(nonYTOutbounds, BuildWireGuardOutbound(&obCreds, w.cluster, tag, mtu, 25, false))
		ytTags = append(ytTags, tag)
	}
	cfg["outbounds"] = nonYTOutbounds

	rawBal, _ := routing["balancers"].([]any)
	rawBal = removeYTBalancers(rawBal)
	balTag := ""
	if len(ytTags) >= 2 {
		balTag = surfsharkYouTubeBalancerTag
		rawBal = append(rawBal, map[string]any{
			"tag":         surfsharkYouTubeBalancerTag,
			"selector":    []string{surfsharkYouTubeTagPrefix},
			"strategy":    map[string]any{"type": "leastPing"},
			"fallbackTag": ytTags[0],
		})
		obsCfg, _ := cfg["observatory"].(map[string]any)
		if obsCfg == nil {
			obsCfg = map[string]any{
				"subjectSelector":   []string{"surfshark-", surfsharkYouTubeTagPrefix},
				"probeURL":          "https://www.google.com/generate_204",
				"probeInterval":     "15s",
				"enableConcurrency": true,
			}
			cfg["observatory"] = obsCfg
		} else {
			var sels []string
			hasYT := false
			if rawSel, ok := obsCfg["subjectSelector"].([]any); ok {
				for _, v := range rawSel {
					if sv, ok := v.(string); ok {
						sels = append(sels, sv)
						if sv == surfsharkYouTubeTagPrefix {
							hasYT = true
						}
					}
				}
			}
			if !hasYT {
				obsCfg["subjectSelector"] = append(sels, surfsharkYouTubeTagPrefix)
			}
		}
	}
	routing["balancers"] = rawBal

	if creds.ResolveDirectIP {
		ensureCleanSurfsharkDNS(cfg)
	}
	cleanedRules := removeYTRules(existingRules)
	if mode == "split" {
		ytRule := map[string]any{
			"type":   "field",
			"domain": []string{"geosite:youtube"},
		}
		if balTag != "" {
			ytRule["balancerTag"] = balTag
		} else {
			ytRule["outboundTag"] = ytTags[0]
		}
		insertAt := len(cleanedRules)
		for i, er := range cleanedRules {
			m, ok := er.(map[string]any)
			if !ok {
				continue
			}
			bt, _ := m["balancerTag"].(string)
			ot, _ := m["outboundTag"].(string)
			if bt == "surfshark-auto" || strings.HasPrefix(ot, "surfshark-") {
				insertAt = i
				break
			}
			if ot == "blocked" {
				if ips, ok := m["ip"].([]any); ok {
					for _, v := range ips {
						if vs, _ := v.(string); strings.EqualFold(vs, "geoip:private") {
							insertAt = i
							break
						}
					}
					if insertAt == i {
						break
					}
				}
			}
		}
		next := make([]any, 0, len(cleanedRules)+1)
		next = append(next, cleanedRules[:insertAt]...)
		next = append(next, ytRule)
		next = append(next, cleanedRules[insertAt:]...)
		cleanedRules = next
	}
	routing["rules"] = cleanedRules

	updatedTpl, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := s.SaveXrayConfigTemplate(string(updatedTpl)); err != nil {
		return nil, err
	}
	primary := winners[0]
	keyWarn := ""
	if reusedCount > 0 {
		keyWarn = fmt.Sprintf("%d YouTube outbound(s) had to reuse an existing WireGuard key; add more keys to your pool to prevent disconnects", reusedCount)
	}
	creds.YouTubeAdFree = SurfsharkYouTubeAdFreeConfig{
		Enabled:            true,
		Mode:               mode,
		CountryCodes:       codes,
		OutboundTag:        ytTags[0],
		BalancerTag:        balTag,
		ActiveTags:         ytTags,
		ActiveCluster:      primary.cluster.ConnectionName,
		ActiveLocation:     strings.TrimSpace(fmt.Sprintf("%s - %s", primary.cluster.CountryCode, primary.cluster.Location)),
		ActivePingMs:       primary.pingMs,
		ActiveMbps:         primary.mbps,
		KeyConflictWarning: keyWarn,
		UpdatedAt:          time.Now().Unix(),
	}
	creds.KeyAudit = nil
	if raw, rErr := json.Marshal(creds); rErr == nil {
		_ = s.SetSurfshark(string(raw))
	}
	xraySvc := &service.XrayService{}
	if err := xraySvc.RestartXray(false); err != nil {
		xraySvc.SetToNeedRestart()
	}
	return &creds.YouTubeAdFree, nil
}
