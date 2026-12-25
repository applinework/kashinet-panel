package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

const opsFailoverSettingKey = "kashinetOpsFailover"

type OpsFailoverPair struct {
	PrimaryTag       string `json:"primaryTag"`
	BackupTag        string `json:"backupTag"`
	ActiveTag        string `json:"activeTag"`
	ConsecutiveFails int    `json:"consecutiveFails"`
	LastSwitchAt     int64  `json:"lastSwitchAt"`
	LastStatus       string `json:"lastStatus"`
	LastCheckAt      int64  `json:"lastCheckAt"`
}

type OpsFailoverConfig struct {
	Enabled          bool              `json:"enabled"`
	FailureThreshold int               `json:"failureThreshold"`
	TelegramAlert    bool              `json:"telegramAlert"`
	Pairs            []OpsFailoverPair `json:"pairs"`
}

type OpsNodeHealth struct {
	ID            int    `json:"id"`
	Name          string `json:"name"`
	Address       string `json:"address"`
	Port          int    `json:"port"`
	Enable        bool   `json:"enable"`
	Status        string `json:"status"`
	LatencyMs     int    `json:"latencyMs"`
	LastHeartbeat int64  `json:"lastHeartbeat"`
	XrayVersion   string `json:"xrayVersion"`
}

type OpsOutboundHealth struct {
	Tag      string `json:"tag"`
	Protocol string `json:"protocol"`
	Source   string `json:"source"`
	Status   string `json:"status"`
	TunIP    string `json:"tunIp,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

type FleetHealthSnapshot struct {
	CheckedAt int64               `json:"checkedAt"`
	Nodes     []OpsNodeHealth     `json:"nodes"`
	Outbounds []OpsOutboundHealth `json:"outbounds"`
	Failover  OpsFailoverConfig   `json:"failover"`
}

type OpsHealthService struct {
	settingService SettingService
}

func (s *OpsHealthService) GetFailoverConfig() OpsFailoverConfig {
	cfg := OpsFailoverConfig{
		Enabled:          false,
		FailureThreshold: 2,
		TelegramAlert:    true,
		Pairs:            []OpsFailoverPair{},
	}
	raw, err := s.settingService.getString(opsFailoverSettingKey)
	if err == nil && strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	if cfg.FailureThreshold < 1 {
		cfg.FailureThreshold = 2
	}
	if cfg.Pairs == nil {
		cfg.Pairs = []OpsFailoverPair{}
	}
	return cfg
}

func (s *OpsHealthService) SaveFailoverConfig(cfg OpsFailoverConfig) error {
	if cfg.FailureThreshold < 1 {
		cfg.FailureThreshold = 1
	}
	cleaned := make([]OpsFailoverPair, 0, len(cfg.Pairs))
	for _, p := range cfg.Pairs {
		p.PrimaryTag = strings.TrimSpace(p.PrimaryTag)
		p.BackupTag = strings.TrimSpace(p.BackupTag)
		if p.PrimaryTag == "" || p.BackupTag == "" || p.PrimaryTag == p.BackupTag {
			continue
		}
		if p.ActiveTag == "" {
			p.ActiveTag = p.PrimaryTag
		}
		cleaned = append(cleaned, p)
	}
	cfg.Pairs = cleaned
	b, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return s.settingService.setString(opsFailoverSettingKey, string(b))
}

func (s *OpsHealthService) GetFleetHealthSnapshot() (*FleetHealthSnapshot, error) {
	db := database.GetDB()
	var nodes []model.Node
	_ = db.Order("id asc").Find(&nodes).Error

	nodeViews := make([]OpsNodeHealth, 0, len(nodes))
	for _, n := range nodes {
		status := n.Status
		if status == "" {
			status = "unknown"
		}
		nodeViews = append(nodeViews, OpsNodeHealth{
			ID:            n.Id,
			Name:          n.Name,
			Address:       n.Address,
			Port:          n.Port,
			Enable:        n.Enable,
			Status:        status,
			LatencyMs:     n.LatencyMs,
			LastHeartbeat: n.LastHeartbeat,
			XrayVersion:   n.XrayVersion,
		})
	}

	outbounds := listAllOutboundsHealth(&s.settingService)
	return &FleetHealthSnapshot{
		CheckedAt: time.Now().Unix(),
		Nodes:     nodeViews,
		Outbounds: outbounds,
		Failover:  s.GetFailoverConfig(),
	}, nil
}

func listAllOutboundsHealth(settingSvc *SettingService) []OpsOutboundHealth {
	out := make([]OpsOutboundHealth, 0)
	ovpnMap := make(map[string]OpenVPNOutboundView)
	if list, err := (&OpenVPNOutboundService{}).List(); err == nil {
		for _, item := range list {
			ovpnMap[item.Tag] = item
		}
	}

	seen := make(map[string]bool)
	if tpl, err := settingSvc.GetXrayConfigTemplate(); err == nil && strings.TrimSpace(tpl) != "" {
		var cfg map[string]any
		if json.Unmarshal([]byte(tpl), &cfg) == nil {
			if rawOuts, ok := cfg["outbounds"].([]any); ok {
				for _, r := range rawOuts {
					m, ok := r.(map[string]any)
					if !ok {
						continue
					}
					tag, _ := m["tag"].(string)
					proto, _ := m["protocol"].(string)
					if tag == "" {
						continue
					}
					seen[tag] = true
					item := OpsOutboundHealth{
						Tag:      tag,
						Protocol: proto,
						Source:   "xray",
						Status:   "configured",
					}
					if ov, exists := ovpnMap[tag]; exists {
						item.Source = "openvpn"
						item.Status = ov.Status
						item.TunIP = ov.TunIP
						item.Detail = ov.LastError
					}
					out = append(out, item)
				}
			}
		}
	}
	for tag, ov := range ovpnMap {
		if seen[tag] {
			continue
		}
		out = append(out, OpsOutboundHealth{
			Tag:      tag,
			Protocol: "openvpn",
			Source:   "openvpn",
			Status:   ov.Status,
			TunIP:    ov.TunIP,
			Detail:   ov.LastError,
		})
	}
	return out
}

// SwitchOutboundRouting rewrites routing.rules[*].outboundTag from fromTag to toTag.
func (s *OpsHealthService) SwitchOutboundRouting(fromTag, toTag string) (int, error) {
	fromTag = strings.TrimSpace(fromTag)
	toTag = strings.TrimSpace(toTag)
	if fromTag == "" || toTag == "" {
		return 0, errors.New("fromTag and toTag are required")
	}
	if fromTag == toTag {
		return 0, nil
	}
	tpl, err := s.settingService.GetXrayConfigTemplate()
	if err != nil {
		return 0, err
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(tpl), &cfg); err != nil {
		return 0, fmt.Errorf("invalid xray template: %w", err)
	}
	routing, _ := cfg["routing"].(map[string]any)
	if routing == nil {
		return 0, nil
	}
	rules, _ := routing["rules"].([]any)
	changed := 0
	for _, r := range rules {
		rm, ok := r.(map[string]any)
		if !ok {
			continue
		}
		if tag, _ := rm["outboundTag"].(string); tag == fromTag {
			rm["outboundTag"] = toTag
			changed++
		}
	}
	if changed > 0 {
		updated, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			return 0, err
		}
		if err := s.settingService.SaveXrayConfigTemplate(string(updated)); err != nil {
			return 0, err
		}
		(&XrayService{}).SetToNeedRestart()
	}
	return changed, nil
}

func (s *OpsHealthService) RunFailoverCheck() {
	cfg := s.GetFailoverConfig()
	if !cfg.Enabled || len(cfg.Pairs) == 0 {
		return
	}
	outHealth := listAllOutboundsHealth(&s.settingService)
	byTag := make(map[string]OpsOutboundHealth, len(outHealth))
	for _, o := range outHealth {
		byTag[o.Tag] = o
	}
	now := time.Now().Unix()
	dirty := false
	for i := range cfg.Pairs {
		p := &cfg.Pairs[i]
		p.LastCheckAt = now
		dirty = true

		primary, exists := byTag[p.PrimaryTag]
		healthy := exists && (primary.Source != "openvpn" || primary.Status == "running")
		if healthy {
			p.ConsecutiveFails = 0
			p.LastStatus = "healthy"
			if p.ActiveTag != p.PrimaryTag {
				_, _ = s.SwitchOutboundRouting(p.ActiveTag, p.PrimaryTag)
				p.ActiveTag = p.PrimaryTag
				p.LastSwitchAt = now
				if cfg.TelegramAlert {
					sendOpsTelegramAlert(fmt.Sprintf("✅ [KashiNet Failover] Outbound '%s' recovered; traffic restored from '%s'.", p.PrimaryTag, p.BackupTag))
				}
			}
		} else {
			p.ConsecutiveFails++
			p.LastStatus = "down"
			if p.ConsecutiveFails >= cfg.FailureThreshold && p.ActiveTag != p.BackupTag {
				if _, err := s.SwitchOutboundRouting(p.ActiveTag, p.BackupTag); err == nil {
					p.ActiveTag = p.BackupTag
					p.LastSwitchAt = now
					if cfg.TelegramAlert {
						sendOpsTelegramAlert(fmt.Sprintf("⚠️ [KashiNet Failover] Outbound '%s' is down (%d checks); switched traffic to '%s'.", p.PrimaryTag, p.ConsecutiveFails, p.BackupTag))
					}
				}
			}
		}
	}
	if dirty {
		_ = s.SaveFailoverConfig(cfg)
	}
}

func sendOpsTelegramAlert(message string) {
	var settingSvc SettingService
	token, _ := settingSvc.GetTgBotToken()
	chatID, _ := settingSvc.GetTgBotChatId()
	if strings.TrimSpace(token) == "" || strings.TrimSpace(chatID) == "" {
		backupCfg := (&AutoBackupService{}).GetConfig()
		if token == "" {
			token = backupCfg.BotToken
		}
		if chatID == "" {
			chatID = backupCfg.ChatID
		}
	}
	token = strings.TrimSpace(token)
	chatID = strings.TrimSpace(chatID)
	if token == "" || chatID == "" {
		return
	}
	firstChat := strings.TrimSpace(strings.Split(chatID, ",")[0])
	if firstChat == "" {
		return
	}
	body, _ := json.Marshal(map[string]any{
		"chat_id": firstChat,
		"text":    message,
	})
	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Post(fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", token), "application/json", bytes.NewReader(body))
	if err == nil && resp != nil {
		_ = resp.Body.Close()
	}
}
