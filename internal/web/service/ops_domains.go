package service

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"net"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

const (
	opsDomainsSettingKey  = "kashinetOpsDomains"
	opsCleanIPsSettingKey = "kashinetOpsCleanIPs"
)

type OpsDomainEntry struct {
	ID            string `json:"id"`
	Domain        string `json:"domain"`
	Role          string `json:"role"` // subscription | cdn | reality
	Port          int    `json:"port"`
	Note          string `json:"note"`
	SSLValid      bool   `json:"sslValid"`
	SSLExpiresAt  int64  `json:"sslExpiresAt"`
	SSLDaysLeft   int    `json:"sslDaysLeft"`
	SSLIssuer     string `json:"sslIssuer"`
	LastCheckedAt int64  `json:"lastCheckedAt"`
	LastError     string `json:"lastError"`
}

type OpsCleanIPConfig struct {
	Enabled       bool     `json:"enabled"`
	Mode          string   `json:"mode"` // round_robin | random
	TargetDomains []string `json:"targetDomains"`
	CleanIPs      []string `json:"cleanIps"`
}

type DomainSwapResult struct {
	InboundsUpdated int64 `json:"inboundsUpdated"`
	HostsUpdated    int64 `json:"hostsUpdated"`
	SettingsUpdated int64 `json:"settingsUpdated"`
}

type OpsDomainService struct {
	settingService SettingService
}

var cleanIPCounter uint64

func (s *OpsDomainService) ListDomains() []OpsDomainEntry {
	out := make([]OpsDomainEntry, 0)
	raw, err := s.settingService.getString(opsDomainsSettingKey)
	if err == nil && strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}

func (s *OpsDomainService) SaveDomains(items []OpsDomainEntry) error {
	cleaned := make([]OpsDomainEntry, 0, len(items))
	for i, it := range items {
		it.Domain = strings.TrimSpace(it.Domain)
		if it.Domain == "" {
			continue
		}
		if it.ID == "" {
			it.ID = fmt.Sprintf("dom-%d-%d", time.Now().UnixNano(), i)
		}
		if it.Port <= 0 || it.Port > 65535 {
			it.Port = 443
		}
		if it.Role == "" {
			it.Role = "cdn"
		}
		cleaned = append(cleaned, it)
	}
	b, err := json.Marshal(cleaned)
	if err != nil {
		return err
	}
	return s.settingService.setString(opsDomainsSettingKey, string(b))
}

func (s *OpsDomainService) CheckDomainSSL(domain string, port int) OpsDomainEntry {
	domain = strings.TrimSpace(domain)
	if port <= 0 || port > 65535 {
		port = 443
	}
	res := OpsDomainEntry{
		Domain:        domain,
		Port:          port,
		LastCheckedAt: time.Now().Unix(),
	}
	if domain == "" {
		res.LastError = "empty domain"
		return res
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	conn, err := tls.DialWithDialer(dialer, "tcp", fmt.Sprintf("%s:%d", domain, port), &tls.Config{
		ServerName:         domain,
		InsecureSkipVerify: true,
	})
	if err != nil {
		res.LastError = err.Error()
		return res
	}
	defer conn.Close()
	certs := conn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		res.LastError = "no certificate returned"
		return res
	}
	cert := certs[0]
	res.SSLValid = time.Now().Before(cert.NotAfter) && time.Now().After(cert.NotBefore)
	res.SSLExpiresAt = cert.NotAfter.Unix()
	res.SSLDaysLeft = int(math.Floor(time.Until(cert.NotAfter).Hours() / 24))
	res.SSLIssuer = cert.Issuer.CommonName
	return res
}

func (s *OpsDomainService) CheckAndUpdateDomainSSL(domain string, port int) ([]OpsDomainEntry, error) {
	items := s.ListDomains()
	checked := s.CheckDomainSSL(domain, port)
	updated := false
	for i := range items {
		if strings.EqualFold(items[i].Domain, strings.TrimSpace(domain)) {
			items[i].SSLValid = checked.SSLValid
			items[i].SSLExpiresAt = checked.SSLExpiresAt
			items[i].SSLDaysLeft = checked.SSLDaysLeft
			items[i].SSLIssuer = checked.SSLIssuer
			items[i].LastCheckedAt = checked.LastCheckedAt
			items[i].LastError = checked.LastError
			updated = true
		}
	}
	if !updated {
		checked.ID = fmt.Sprintf("dom-%d", time.Now().UnixNano())
		checked.Role = "cdn"
		items = append(items, checked)
	}
	if err := s.SaveDomains(items); err != nil {
		return nil, err
	}
	return items, nil
}

func (s *OpsDomainService) SwapDomain(oldDomain, newDomain string) (*DomainSwapResult, error) {
	oldDomain = strings.TrimSpace(oldDomain)
	newDomain = strings.TrimSpace(newDomain)
	if oldDomain == "" || newDomain == "" {
		return nil, errors.New("oldDomain and newDomain are required")
	}
	if oldDomain == newDomain {
		return nil, errors.New("oldDomain and newDomain must be different")
	}

	db := database.GetDB()
	res := &DomainSwapResult{}

	// 1. Update inbounds stream_settings
	var inbounds []model.Inbound
	if err := db.Find(&inbounds).Error; err == nil {
		for _, inb := range inbounds {
			if strings.Contains(inb.StreamSettings, oldDomain) {
				next := strings.ReplaceAll(inb.StreamSettings, oldDomain, newDomain)
				if err := db.Model(&model.Inbound{}).Where("id = ?", inb.Id).Update("stream_settings", next).Error; err == nil {
					res.InboundsUpdated++
				}
			}
		}
	}

	// 2. Update hosts address / sni / host
	var hosts []model.Host
	if err := db.Find(&hosts).Error; err == nil {
		for _, h := range hosts {
			updates := map[string]any{}
			if strings.Contains(h.Address, oldDomain) {
				updates["address"] = strings.ReplaceAll(h.Address, oldDomain, newDomain)
			}
			if strings.Contains(h.SNI, oldDomain) {
				updates["sni"] = strings.ReplaceAll(h.SNI, oldDomain, newDomain)
			}
			if strings.Contains(h.Host, oldDomain) {
				updates["host"] = strings.ReplaceAll(h.Host, oldDomain, newDomain)
			}
			if len(updates) > 0 {
				if err := db.Model(&model.Host{}).Where("id = ?", h.Id).Updates(updates).Error; err == nil {
					res.HostsUpdated++
				}
			}
		}
	}

	// 3. Update subscription URL settings
	for _, key := range []string{"subDomain", "subURI", "subJsonURI"} {
		val, err := s.settingService.getString(key)
		if err == nil && strings.Contains(val, oldDomain) {
			next := strings.ReplaceAll(val, oldDomain, newDomain)
			if err := s.settingService.setString(key, next); err == nil {
				res.SettingsUpdated++
			}
		}
	}

	if res.InboundsUpdated > 0 || res.HostsUpdated > 0 {
		(&XrayService{}).SetToNeedRestart()
	}
	return res, nil
}

func (s *OpsDomainService) GetCleanIPConfig() OpsCleanIPConfig {
	cfg := OpsCleanIPConfig{
		Enabled:       false,
		Mode:          "round_robin",
		TargetDomains: []string{},
		CleanIPs:      []string{},
	}
	raw, err := s.settingService.getString(opsCleanIPsSettingKey)
	if err == nil && strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	if cfg.Mode != "random" {
		cfg.Mode = "round_robin"
	}
	if cfg.TargetDomains == nil {
		cfg.TargetDomains = []string{}
	}
	if cfg.CleanIPs == nil {
		cfg.CleanIPs = []string{}
	}
	return cfg
}

func (s *OpsDomainService) SaveCleanIPConfig(cfg OpsCleanIPConfig) error {
	if cfg.Mode != "random" {
		cfg.Mode = "round_robin"
	}
	ips := make([]string, 0, len(cfg.CleanIPs))
	for _, ip := range cfg.CleanIPs {
		ip = strings.TrimSpace(ip)
		if ip != "" {
			ips = append(ips, ip)
		}
	}
	domains := make([]string, 0, len(cfg.TargetDomains))
	for _, d := range cfg.TargetDomains {
		d = strings.TrimSpace(d)
		if d != "" {
			domains = append(domains, d)
		}
	}
	cfg.CleanIPs = ips
	cfg.TargetDomains = domains
	b, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return s.settingService.setString(opsCleanIPsSettingKey, string(b))
}

// ApplyCleanIPRotation rotates the host of matching vless:// and trojan:// URIs
// to configured clean Cloudflare IPs while preserving sni/host parameters.
func ApplyCleanIPRotation(links []string) []string {
	if len(links) == 0 {
		return links
	}
	cfg := (&OpsDomainService{}).GetCleanIPConfig()
	return ApplyCleanIPRotationWithConfig(links, cfg)
}

func ApplyCleanIPRotationWithConfig(links []string, cfg OpsCleanIPConfig) []string {
	if !cfg.Enabled || len(cfg.CleanIPs) == 0 || len(links) == 0 {
		return links
	}
	targets := make(map[string]bool, len(cfg.TargetDomains))
	for _, d := range cfg.TargetDomains {
		targets[strings.ToLower(strings.TrimSpace(d))] = true
	}

	out := make([]string, len(links))
	for i, link := range links {
		if !strings.HasPrefix(link, "vless://") && !strings.HasPrefix(link, "trojan://") {
			out[i] = link
			continue
		}
		u, err := url.Parse(link)
		if err != nil || u.Host == "" {
			out[i] = link
			continue
		}
		origHost := u.Hostname()
		if len(targets) > 0 && !targets[strings.ToLower(origHost)] {
			out[i] = link
			continue
		}
		var picked string
		if cfg.Mode == "random" {
			picked = cfg.CleanIPs[rand.Intn(len(cfg.CleanIPs))]
		} else {
			idx := atomic.AddUint64(&cleanIPCounter, 1) - 1
			picked = cfg.CleanIPs[idx%uint64(len(cfg.CleanIPs))]
		}
		port := u.Port()
		if strings.Contains(picked, ":") && !strings.HasPrefix(picked, "[") {
			picked = "[" + picked + "]"
		}
		if port != "" {
			u.Host = picked + ":" + port
		} else {
			u.Host = picked
		}
		out[i] = u.String()
	}
	return out
}
