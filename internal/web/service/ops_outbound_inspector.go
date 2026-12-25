package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type OutboundServiceProbe struct {
	Service   string `json:"service"`
	Status    string `json:"status"` // unlocked | blocked | error
	HTTPCode  int    `json:"httpCode"`
	LatencyMs int64  `json:"latencyMs"`
}

type OutboundInspectResult struct {
	Tag         string                 `json:"tag"`
	Protocol    string                 `json:"protocol"`
	ExitIP      string                 `json:"exitIp"`
	Country     string                 `json:"country"`
	CountryCode string                 `json:"countryCode"`
	ISP         string                 `json:"isp"`
	PingMs      int64                  `json:"pingMs"`
	Services    []OutboundServiceProbe `json:"services"`
	Error       string                 `json:"error,omitempty"`
}

type OpsBalancerView struct {
	Tag         string   `json:"tag"`
	Selector    []string `json:"selector"`
	Strategy    string   `json:"strategy"`
	FallbackTag string   `json:"fallbackTag"`
}

type OpsBalancerRequest struct {
	Tag         string   `json:"tag"`
	Selector    []string `json:"selector"`
	Strategy    string   `json:"strategy"`
	FallbackTag string   `json:"fallbackTag"`
}

type OpsOutboundInspectorService struct {
	settingService SettingService
}

func (s *OpsOutboundInspectorService) buildClientForOutbound(tag string) (*http.Client, string, error) {
	transport := &http.Transport{
		DialContext: (&net.Dialer{Timeout: 6 * time.Second}).DialContext,
	}
	proto := "direct"

	if list, _, err := (&OpenVPNOutboundService{}).List(); err == nil {
		for _, ov := range list {
			if ov.Tag == tag {
				proto = "openvpn"
				if ov.Status == "running" && strings.TrimSpace(ov.TunIP) != "" {
					ip := net.ParseIP(strings.TrimSpace(ov.TunIP))
					if ip != nil {
						dialer := &net.Dialer{
							Timeout:   6 * time.Second,
							LocalAddr: &net.TCPAddr{IP: ip},
						}
						transport.DialContext = dialer.DialContext
					}
				}
				return &http.Client{Transport: transport, Timeout: 8 * time.Second}, proto, nil
			}
		}
	}

	tpl, err := s.settingService.GetXrayConfigTemplate()
	if err == nil && strings.TrimSpace(tpl) != "" {
		var cfg map[string]any
		if json.Unmarshal([]byte(tpl), &cfg) == nil {
			if rawOuts, ok := cfg["outbounds"].([]any); ok {
				for _, r := range rawOuts {
					m, ok := r.(map[string]any)
					if !ok {
						continue
					}
					if t, _ := m["tag"].(string); t != tag {
						continue
					}
					if p, _ := m["protocol"].(string); p != "" {
						proto = p
					}
					if sendThrough, _ := m["sendThrough"].(string); strings.TrimSpace(sendThrough) != "" {
						if ip := net.ParseIP(strings.TrimSpace(sendThrough)); ip != nil {
							dialer := &net.Dialer{
								Timeout:   6 * time.Second,
								LocalAddr: &net.TCPAddr{IP: ip},
							}
							transport.DialContext = dialer.DialContext
						}
					}
					if (proto == "http" || proto == "socks") && m["settings"] != nil {
						if sm, ok := m["settings"].(map[string]any); ok {
							if servers, ok := sm["servers"].([]any); ok && len(servers) > 0 {
								if srv, ok := servers[0].(map[string]any); ok {
									addr, _ := srv["address"].(string)
									port, _ := srv["port"].(float64)
									if addr != "" && port > 0 {
										scheme := "http"
										if proto == "socks" {
											scheme = "socks5"
										}
										if pu, err := url.Parse(fmt.Sprintf("%s://%s:%d", scheme, addr, int(port))); err == nil {
											transport.Proxy = http.ProxyURL(pu)
										}
									}
								}
							}
						}
					}
					break
				}
			}
		}
	}

	return &http.Client{Transport: transport, Timeout: 8 * time.Second}, proto, nil
}

func (s *OpsOutboundInspectorService) InspectOutbound(tag string) (*OutboundInspectResult, error) {
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return nil, errors.New("outbound tag is required")
	}
	client, proto, err := s.buildClientForOutbound(tag)
	if err != nil {
		return nil, err
	}
	res := &OutboundInspectResult{
		Tag:      tag,
		Protocol: proto,
		Services: make([]OutboundServiceProbe, 0, 5),
	}

	start := time.Now()
	resp, err := client.Get("http://ip-api.com/json/?fields=status,country,countryCode,isp,query")
	res.PingMs = time.Since(start).Milliseconds()
	if err == nil && resp != nil {
		defer resp.Body.Close()
		var geo struct {
			Status      string `json:"status"`
			Country     string `json:"country"`
			CountryCode string `json:"countryCode"`
			ISP         string `json:"isp"`
			Query       string `json:"query"`
		}
		if json.NewDecoder(resp.Body).Decode(&geo) == nil && geo.Query != "" {
			res.ExitIP = geo.Query
			res.Country = geo.Country
			res.CountryCode = geo.CountryCode
			res.ISP = geo.ISP
		}
	} else if err != nil {
		res.Error = err.Error()
	}

	targets := []struct {
		name string
		url  string
	}{
		{"ChatGPT", "https://chatgpt.com"},
		{"YouTube", "https://www.youtube.com/generate_204"},
		{"Instagram", "https://www.instagram.com"},
		{"Spotify", "https://open.spotify.com"},
		{"Telegram", "https://api.telegram.org"},
	}

	results := make([]OutboundServiceProbe, len(targets))
	var wg sync.WaitGroup
	for i, tgt := range targets {
		wg.Add(1)
		go func(idx int, name, targetURL string) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
			req.Header.Set("User-Agent", "Mozilla/5.0 KashiNet-Inspector")
			t0 := time.Now()
			r, e := client.Do(req)
			lat := time.Since(t0).Milliseconds()
			probe := OutboundServiceProbe{
				Service:   name,
				LatencyMs: lat,
			}
			if e != nil {
				probe.Status = "error"
			} else {
				probe.HTTPCode = r.StatusCode
				_ = r.Body.Close()
				if r.StatusCode == http.StatusForbidden || r.StatusCode == http.StatusUnavailableForLegalReasons {
					probe.Status = "blocked"
				} else if r.StatusCode >= 200 && r.StatusCode < 400 {
					probe.Status = "unlocked"
				} else {
					probe.Status = "blocked"
				}
			}
			results[idx] = probe
		}(i, tgt.name, tgt.url)
	}
	wg.Wait()
	res.Services = results
	return res, nil
}

func (s *OpsOutboundInspectorService) ListBalancers() ([]OpsBalancerView, error) {
	tpl, err := s.settingService.GetXrayConfigTemplate()
	if err != nil {
		return nil, err
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(tpl), &cfg); err != nil {
		return []OpsBalancerView{}, nil
	}
	routing, _ := cfg["routing"].(map[string]any)
	if routing == nil {
		return []OpsBalancerView{}, nil
	}
	raw, _ := routing["balancers"].([]any)
	out := make([]OpsBalancerView, 0, len(raw))
	for _, r := range raw {
		m, ok := r.(map[string]any)
		if !ok {
			continue
		}
		tag, _ := m["tag"].(string)
		fallback, _ := m["fallbackTag"].(string)
		strategy := "random"
		if st, ok := m["strategy"].(map[string]any); ok {
			if t, _ := st["type"].(string); t != "" {
				strategy = t
			}
		}
		selectors := make([]string, 0)
		if sel, ok := m["selector"].([]any); ok {
			for _, s := range sel {
				if sv, ok := s.(string); ok {
					selectors = append(selectors, sv)
				}
			}
		}
		out = append(out, OpsBalancerView{
			Tag:         tag,
			Selector:    selectors,
			Strategy:    strategy,
			FallbackTag: fallback,
		})
	}
	return out, nil
}

func (s *OpsOutboundInspectorService) UpsertBalancer(req OpsBalancerRequest) error {
	req.Tag = strings.TrimSpace(req.Tag)
	if req.Tag == "" {
		return errors.New("balancer tag is required")
	}
	if len(req.Selector) == 0 {
		return errors.New("at least one outbound selector is required")
	}
	if req.Strategy == "" {
		req.Strategy = "leastPing"
	}

	tpl, err := s.settingService.GetXrayConfigTemplate()
	if err != nil {
		return err
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(tpl), &cfg); err != nil {
		return fmt.Errorf("invalid xray template: %w", err)
	}
	routing, _ := cfg["routing"].(map[string]any)
	if routing == nil {
		routing = map[string]any{}
		cfg["routing"] = routing
	}
	rawBal, _ := routing["balancers"].([]any)
	entry := map[string]any{
		"tag":      req.Tag,
		"selector": req.Selector,
		"strategy": map[string]any{"type": req.Strategy},
	}
	if strings.TrimSpace(req.FallbackTag) != "" {
		entry["fallbackTag"] = strings.TrimSpace(req.FallbackTag)
	}

	replaced := false
	for i, r := range rawBal {
		if m, ok := r.(map[string]any); ok {
			if t, _ := m["tag"].(string); t == req.Tag {
				rawBal[i] = entry
				replaced = true
				break
			}
		}
	}
	if !replaced {
		rawBal = append(rawBal, entry)
	}
	routing["balancers"] = rawBal

	if req.Strategy == "leastPing" || req.Strategy == "leastLoad" {
		obs, _ := cfg["observatory"].(map[string]any)
		if obs == nil {
			obs = map[string]any{
				"subjectSelector": req.Selector,
				"probeUrl":        "https://www.google.com/generate_204",
				"probeInterval":   "30s",
			}
		} else {
			subjects := make([]string, 0)
			seen := map[string]bool{}
			if existing, ok := obs["subjectSelector"].([]any); ok {
				for _, x := range existing {
					if sv, ok := x.(string); ok && !seen[sv] {
						seen[sv] = true
						subjects = append(subjects, sv)
					}
				}
			}
			for _, sv := range req.Selector {
				if !seen[sv] {
					seen[sv] = true
					subjects = append(subjects, sv)
				}
			}
			obs["subjectSelector"] = subjects
		}
		cfg["observatory"] = obs
	}

	updated, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := s.settingService.SaveXrayConfigTemplate(string(updated)); err != nil {
		return err
	}
	(&XrayService{}).SetToNeedRestart()
	return nil
}

func (s *OpsOutboundInspectorService) DeleteBalancer(tag string) error {
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return errors.New("balancer tag is required")
	}
	tpl, err := s.settingService.GetXrayConfigTemplate()
	if err != nil {
		return err
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(tpl), &cfg); err != nil {
		return err
	}
	routing, _ := cfg["routing"].(map[string]any)
	if routing == nil {
		return nil
	}
	rawBal, _ := routing["balancers"].([]any)
	next := make([]any, 0, len(rawBal))
	for _, r := range rawBal {
		if m, ok := r.(map[string]any); ok {
			if t, _ := m["tag"].(string); t == tag {
				continue
			}
		}
		next = append(next, r)
	}
	routing["balancers"] = next
	updated, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := s.settingService.SaveXrayConfigTemplate(string(updated)); err != nil {
		return err
	}
	(&XrayService{}).SetToNeedRestart()
	return nil
}
