package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

const (
	opsAntiAbuseConfigKey = "kashinetOpsAntiAbuse"
	opsAntiAbuseStateKey  = "kashinetOpsAbuseState"
)

type OpsAntiAbuseConfig struct {
	Enabled            bool `json:"enabled"`
	DefaultMaxIPs      int  `json:"defaultMaxIps"`
	TelegramAlert      bool `json:"telegramAlert"`
	TempDisableMinutes int  `json:"tempDisableMinutes"`
	AutoBanStrikes     int  `json:"autoBanStrikes"`
}

type OpsClientAbuseRecord struct {
	Email           string   `json:"email"`
	Strikes         int      `json:"strikes"`
	State           string   `json:"state"` // ok | warned | throttled | banned
	LastViolationAt int64    `json:"lastViolationAt"`
	UnbanAt         int64    `json:"unbanAt"`
	LastIPs         []string `json:"lastIps"`
}

type OpsLiveClientView struct {
	Email      string   `json:"email"`
	IPs        []string `json:"ips"`
	IPCount    int      `json:"ipCount"`
	MaxIPs     int      `json:"maxIps"`
	Violating  bool     `json:"violating"`
	State      string   `json:"state"`
	Strikes    int      `json:"strikes"`
	UnbanAt    int64    `json:"unbanAt"`
	TotalBytes int64    `json:"totalBytes"`
}

type OpsTopConsumerView struct {
	Email      string `json:"email"`
	Up         int64  `json:"up"`
	Down       int64  `json:"down"`
	TotalUsed  int64  `json:"totalUsed"`
	LimitBytes int64  `json:"limitBytes"`
	Enable     bool   `json:"enable"`
}

type OpsAbuseSnapshot struct {
	Config       OpsAntiAbuseConfig   `json:"config"`
	LiveClients  []OpsLiveClientView  `json:"liveClients"`
	TopConsumers []OpsTopConsumerView `json:"topConsumers"`
	TotalIPs     int                  `json:"totalIps"`
	FlaggedCount int                  `json:"flaggedCount"`
	BannedCount  int                  `json:"bannedCount"`
}

type OpsAntiAbuseService struct {
	settingService SettingService
	inboundService InboundService
}

func (s *OpsAntiAbuseService) GetConfig() OpsAntiAbuseConfig {
	cfg := OpsAntiAbuseConfig{
		Enabled:            false,
		DefaultMaxIPs:      3,
		TelegramAlert:      true,
		TempDisableMinutes: 15,
		AutoBanStrikes:     3,
	}
	raw, err := s.settingService.getString(opsAntiAbuseConfigKey)
	if err == nil && strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	if cfg.DefaultMaxIPs < 1 {
		cfg.DefaultMaxIPs = 3
	}
	if cfg.TempDisableMinutes < 1 {
		cfg.TempDisableMinutes = 15
	}
	if cfg.AutoBanStrikes < 2 {
		cfg.AutoBanStrikes = 3
	}
	return cfg
}

func (s *OpsAntiAbuseService) SaveConfig(cfg OpsAntiAbuseConfig) error {
	if cfg.DefaultMaxIPs < 1 {
		cfg.DefaultMaxIPs = 1
	}
	if cfg.TempDisableMinutes < 1 {
		cfg.TempDisableMinutes = 1
	}
	if cfg.AutoBanStrikes < 2 {
		cfg.AutoBanStrikes = 2
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return s.settingService.setString(opsAntiAbuseConfigKey, string(b))
}

func (s *OpsAntiAbuseService) loadState() map[string]OpsClientAbuseRecord {
	state := make(map[string]OpsClientAbuseRecord)
	raw, err := s.settingService.getString(opsAntiAbuseStateKey)
	if err == nil && strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &state)
	}
	return state
}

func (s *OpsAntiAbuseService) saveState(state map[string]OpsClientAbuseRecord) error {
	b, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return s.settingService.setString(opsAntiAbuseStateKey, string(b))
}

func parseFreshIPs(raw string, cutoff int64) []string {
	var entries []model.ClientIpEntry
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		return nil
	}
	seen := make(map[string]bool)
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.Timestamp > 0 && e.Timestamp < cutoff {
			continue
		}
		if e.IP != "" && !seen[e.IP] {
			seen[e.IP] = true
			out = append(out, e.IP)
		}
	}
	sort.Strings(out)
	return out
}

func (s *OpsAntiAbuseService) GetLiveAbuseSnapshot() (*OpsAbuseSnapshot, error) {
	cfg := s.GetConfig()
	state := s.loadState()
	db := database.GetDB()

	var ipRows []model.InboundClientIps
	_ = db.Find(&ipRows).Error

	var traffics []xray.ClientTraffic
	_ = db.Find(&traffics).Error
	trafficByEmail := make(map[string]xray.ClientTraffic, len(traffics))
	topConsumers := make([]OpsTopConsumerView, 0, len(traffics))
	for _, t := range traffics {
		trafficByEmail[t.Email] = t
		topConsumers = append(topConsumers, OpsTopConsumerView{
			Email:      t.Email,
			Up:         t.Up,
			Down:       t.Down,
			TotalUsed:  t.Up + t.Down,
			LimitBytes: t.Total,
			Enable:     t.Enable,
		})
	}
	sort.Slice(topConsumers, func(i, j int) bool {
		return topConsumers[i].TotalUsed > topConsumers[j].TotalUsed
	})
	if len(topConsumers) > 25 {
		topConsumers = topConsumers[:25]
	}

	cutoff := time.Now().Unix() - 30*60
	live := make([]OpsLiveClientView, 0, len(ipRows))
	totalIPs := 0
	flagged := 0
	banned := 0
	seen := make(map[string]bool)

	for _, row := range ipRows {
		ips := parseFreshIPs(row.Ips, cutoff)
		if len(ips) == 0 {
			continue
		}
		seen[row.ClientEmail] = true
		rec := state[row.ClientEmail]
		if rec.State == "" {
			rec.State = "ok"
		}
		violating := len(ips) > cfg.DefaultMaxIPs
		if violating {
			flagged++
		}
		if rec.State == "banned" || rec.State == "throttled" {
			banned++
		}
		totalIPs += len(ips)
		t := trafficByEmail[row.ClientEmail]
		live = append(live, OpsLiveClientView{
			Email:      row.ClientEmail,
			IPs:        ips,
			IPCount:    len(ips),
			MaxIPs:     cfg.DefaultMaxIPs,
			Violating:  violating,
			State:      rec.State,
			Strikes:    rec.Strikes,
			UnbanAt:    rec.UnbanAt,
			TotalBytes: t.Up + t.Down,
		})
	}

	for email, rec := range state {
		if seen[email] || rec.State == "ok" || rec.State == "" {
			continue
		}
		if rec.State == "banned" || rec.State == "throttled" {
			banned++
		}
		t := trafficByEmail[email]
		live = append(live, OpsLiveClientView{
			Email:      email,
			IPs:        rec.LastIPs,
			IPCount:    len(rec.LastIPs),
			MaxIPs:     cfg.DefaultMaxIPs,
			Violating:  false,
			State:      rec.State,
			Strikes:    rec.Strikes,
			UnbanAt:    rec.UnbanAt,
			TotalBytes: t.Up + t.Down,
		})
	}

	sort.Slice(live, func(i, j int) bool {
		if live[i].Violating != live[j].Violating {
			return live[i].Violating
		}
		return live[i].IPCount > live[j].IPCount
	})

	return &OpsAbuseSnapshot{
		Config:       cfg,
		LiveClients:  live,
		TopConsumers: topConsumers,
		TotalIPs:     totalIPs,
		FlaggedCount: flagged,
		BannedCount:  banned,
	}, nil
}

func (s *OpsAntiAbuseService) setClientEnabled(email string, enable bool) error {
	db := database.GetDB()
	if err := db.Model(&xray.ClientTraffic{}).Where("email = ?", email).Update("enable", enable).Error; err != nil {
		return err
	}
	(&XrayService{}).SetToNeedRestart()
	return nil
}

func (s *OpsAntiAbuseService) UnbanClient(email string) error {
	email = strings.TrimSpace(email)
	if email == "" {
		return errors.New("email is required")
	}
	state := s.loadState()
	delete(state, email)
	_ = s.saveState(state)
	return s.setClientEnabled(email, true)
}

func (s *OpsAntiAbuseService) RunAntiAbuseCheck() {
	cfg := s.GetConfig()
	if !cfg.Enabled {
		return
	}
	state := s.loadState()
	now := time.Now().Unix()
	dirty := false

	// Auto-unban throttled clients whose temporary disable expired.
	for email, rec := range state {
		if rec.State == "throttled" && rec.UnbanAt > 0 && rec.UnbanAt <= now {
			_ = s.setClientEnabled(email, true)
			rec.State = "warned"
			rec.UnbanAt = 0
			state[email] = rec
			dirty = true
			if cfg.TelegramAlert {
				sendOpsTelegramAlert(fmt.Sprintf("✅ [KashiNet Anti-Abuse] Client '%s' auto-reenabled after temporary restriction.", email))
			}
		}
	}

	db := database.GetDB()
	var ipRows []model.InboundClientIps
	if err := db.Find(&ipRows).Error; err != nil {
		if dirty {
			_ = s.saveState(state)
		}
		return
	}
	cutoff := now - 30*60
	for _, row := range ipRows {
		ips := parseFreshIPs(row.Ips, cutoff)
		if len(ips) <= cfg.DefaultMaxIPs {
			continue
		}
		rec := state[row.ClientEmail]
		rec.Email = row.ClientEmail
		rec.LastIPs = ips
		if rec.State == "banned" || rec.State == "throttled" {
			state[row.ClientEmail] = rec
			dirty = true
			continue
		}
		rec.Strikes++
		rec.LastViolationAt = now
		dirty = true

		if rec.Strikes == 1 {
			rec.State = "warned"
			if cfg.TelegramAlert {
				sendOpsTelegramAlert(fmt.Sprintf("⚠️ [KashiNet Anti-Abuse] Warning for '%s': %d active IPs (limit %d).", row.ClientEmail, len(ips), cfg.DefaultMaxIPs))
			}
		} else if rec.Strikes < cfg.AutoBanStrikes {
			rec.State = "throttled"
			rec.UnbanAt = now + int64(cfg.TempDisableMinutes*60)
			_ = s.setClientEnabled(row.ClientEmail, false)
			if cfg.TelegramAlert {
				sendOpsTelegramAlert(fmt.Sprintf("⏳ [KashiNet Anti-Abuse] '%s' temporarily disabled for %dm (strike %d, %d IPs).", row.ClientEmail, cfg.TempDisableMinutes, rec.Strikes, len(ips)))
			}
		} else {
			rec.State = "banned"
			rec.UnbanAt = 0
			_ = s.setClientEnabled(row.ClientEmail, false)
			if cfg.TelegramAlert {
				sendOpsTelegramAlert(fmt.Sprintf("🚫 [KashiNet Anti-Abuse] '%s' auto-banned after %d strikes (%d active IPs).", row.ClientEmail, rec.Strikes, len(ips)))
			}
		}
		state[row.ClientEmail] = rec
	}

	if dirty {
		_ = s.saveState(state)
	}
}
