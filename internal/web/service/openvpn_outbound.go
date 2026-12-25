package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
)

const openvpnConfigDir = "/etc/x-ui/openvpn"

var (
	openvpnTagRegex = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,47}$`)

	openvpnMu        sync.Mutex
	openvpnProcesses = map[int]*exec.Cmd{}

	// Blocked directives prevent arbitrary script execution, global default-route
	// hijacking, daemonizing away from supervision, or interface collisions.
	blockedOVPNDirectives = map[string]struct{}{
		"up":                    {},
		"down":                  {},
		"route-up":              {},
		"route-pre-down":        {},
		"ipchange":              {},
		"client-connect":        {},
		"client-disconnect":     {},
		"learn-address":         {},
		"auth-user-pass-verify": {},
		"tls-verify":            {},
		"plugin":                {},
		"script-security":       {},
		"dev":                   {},
		"dev-type":              {},
		"redirect-gateway":      {},
		"route-nopull":          {},
		"auth-user-pass":        {},
		"daemon":                {},
		"log":                   {},
		"log-append":            {},
		"writepid":              {},
		"management":            {},
		"cd":                    {},
		"chroot":                {},
		"user":                  {},
		"group":                 {},
		"setenv":                {},
	}
)

type OpenVPNOutboundView struct {
	Id            int    `json:"id"`
	Tag           string `json:"tag"`
	Remark        string `json:"remark"`
	Enabled       bool   `json:"enabled"`
	ConfigOVPN    string `json:"configOvpn"`
	Username      string `json:"username"`
	HasPassword   bool   `json:"hasPassword"`
	InterfaceName string `json:"interfaceName"`
	TunIP         string `json:"tunIp"`
	Status        string `json:"status"`
	LastError     string `json:"lastError"`
	CreatedAt     int64  `json:"createdAt"`
	UpdatedAt     int64  `json:"updatedAt"`
}

type OpenVPNOutboundRequest struct {
	Tag           string `json:"tag"`
	Remark        string `json:"remark"`
	Enabled       bool   `json:"enabled"`
	ConfigOVPN    string `json:"configOvpn"`
	Username      string `json:"username"`
	Password      string `json:"password"`
	ClearPassword bool   `json:"clearPassword"`
}

type OpenVPNOutboundService struct {
	settingService SettingService
}

func openvpnToView(row model.OpenVPNOutbound) OpenVPNOutboundView {
	return OpenVPNOutboundView{
		Id:            row.Id,
		Tag:           row.Tag,
		Remark:        row.Remark,
		Enabled:       row.Enabled,
		ConfigOVPN:    row.ConfigOVPN,
		Username:      row.Username,
		HasPassword:   row.Password != "",
		InterfaceName: row.InterfaceName,
		TunIP:         row.TunIP,
		Status:        row.Status,
		LastError:     row.LastError,
		CreatedAt:     row.CreatedAt,
		UpdatedAt:     row.UpdatedAt,
	}
}

func openvpnInterfaceName(id int) string {
	return fmt.Sprintf("ovpn%d", id)
}

func openvpnRouteTable(id int) int {
	return 200 + id
}

// SanitizeOVPNConfig validates an uploaded/pasted .ovpn profile, strips unsafe
// or conflicting directives while preserving inline TLS/key blocks, and appends
// hardened isolation options (dedicated tun device, route-nopull, script-security 1).
func SanitizeOVPNConfig(raw, iface, authFile string) (string, error) {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("OpenVPN config (.ovpn) is required")
	}

	lines := strings.Split(raw, "\n")
	out := make([]string, 0, len(lines)+10)
	inInlineBlock := false
	hasRemote := false

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if inInlineBlock {
			out = append(out, line)
			if strings.HasPrefix(trimmed, "</") && strings.HasSuffix(trimmed, ">") {
				inInlineBlock = false
			}
			continue
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
			continue
		}
		if strings.HasPrefix(trimmed, "<") && strings.HasSuffix(trimmed, ">") && !strings.HasPrefix(trimmed, "</") {
			inInlineBlock = true
			out = append(out, trimmed)
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) == 0 {
			continue
		}
		directive := strings.ToLower(fields[0])
		if directive == "remote" {
			hasRemote = true
		}
		if _, blocked := blockedOVPNDirectives[directive]; blocked {
			continue
		}
		out = append(out, trimmed)
	}

	if !hasRemote {
		return "", errors.New("OpenVPN config must contain at least one 'remote' directive")
	}

	if strings.TrimSpace(iface) == "" {
		iface = "ovpn1"
	}
	out = append(out,
		"dev "+iface,
		"dev-type tun",
		"route-nopull",
		`pull-filter ignore "redirect-gateway"`,
		"script-security 1",
		"auth-nocache",
		"persist-key",
		"persist-tun",
	)
	if strings.TrimSpace(authFile) != "" {
		out = append(out, "auth-user-pass "+authFile)
	}
	return strings.Join(out, "\n") + "\n", nil
}

// UpsertOpenVPNXrayOutbound inserts or updates a freedom outbound bound to the
// OpenVPN tun interface and IP inside the Xray config template JSON.
func UpsertOpenVPNXrayOutbound(templateJSON, tag, iface, tunIP string) (string, error) {
	var cfg map[string]any
	if err := json.Unmarshal([]byte(templateJSON), &cfg); err != nil {
		return "", fmt.Errorf("parse xray template JSON: %w", err)
	}
	entry := map[string]any{
		"tag":      tag,
		"protocol": "freedom",
		"settings": map[string]any{
			"domainStrategy": "UseIPv4",
		},
		"streamSettings": map[string]any{
			"sockopt": map[string]any{
				"interface": iface,
			},
		},
	}
	if strings.TrimSpace(tunIP) != "" {
		entry["sendThrough"] = strings.TrimSpace(tunIP)
	}

	var outbounds []any
	if raw, ok := cfg["outbounds"].([]any); ok {
		outbounds = raw
	}
	replaced := false
	for i, item := range outbounds {
		if m, ok := item.(map[string]any); ok {
			if t, _ := m["tag"].(string); t == tag {
				outbounds[i] = entry
				replaced = true
				break
			}
		}
	}
	if !replaced {
		outbounds = append(outbounds, entry)
	}
	cfg["outbounds"] = outbounds
	encoded, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

// RemoveOpenVPNXrayOutbound removes the outbound matching tag from the Xray config template JSON.
func RemoveOpenVPNXrayOutbound(templateJSON, tag string) (string, error) {
	var cfg map[string]any
	if err := json.Unmarshal([]byte(templateJSON), &cfg); err != nil {
		return "", fmt.Errorf("parse xray template JSON: %w", err)
	}
	raw, ok := cfg["outbounds"].([]any)
	if !ok {
		return templateJSON, nil
	}
	filtered := make([]any, 0, len(raw))
	changed := false
	for _, item := range raw {
		if m, ok := item.(map[string]any); ok {
			if t, _ := m["tag"].(string); t == tag {
				changed = true
				continue
			}
		}
		filtered = append(filtered, item)
	}
	if !changed {
		return templateJSON, nil
	}
	cfg["outbounds"] = filtered
	encoded, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func (s *OpenVPNOutboundService) List() ([]OpenVPNOutboundView, bool, error) {
	_, lookErr := exec.LookPath("openvpn")
	installed := lookErr == nil

	db := database.GetDB()
	var rows []model.OpenVPNOutbound
	if err := db.Order("id ASC").Find(&rows).Error; err != nil {
		return nil, installed, err
	}
	out := make([]OpenVPNOutboundView, 0, len(rows))
	for _, r := range rows {
		out = append(out, openvpnToView(r))
	}
	return out, installed, nil
}

func (s *OpenVPNOutboundService) Create(req OpenVPNOutboundRequest) (*OpenVPNOutboundView, error) {
	tag := strings.TrimSpace(req.Tag)
	if !openvpnTagRegex.MatchString(tag) {
		return nil, errors.New("tag must be 1-48 chars (letters, numbers, -, _)")
	}
	if _, err := SanitizeOVPNConfig(req.ConfigOVPN, "ovpn0", ""); err != nil {
		return nil, err
	}
	db := database.GetDB()
	row := &model.OpenVPNOutbound{
		Tag:        tag,
		Remark:     strings.TrimSpace(req.Remark),
		Enabled:    req.Enabled,
		ConfigOVPN: strings.TrimSpace(req.ConfigOVPN),
		Username:   strings.TrimSpace(req.Username),
		Password:   req.Password,
		Status:     "stopped",
	}
	if err := db.Create(row).Error; err != nil {
		return nil, err
	}
	iface := openvpnInterfaceName(row.Id)
	_ = db.Model(&model.OpenVPNOutbound{}).Where("id = ?", row.Id).Update("interface_name", iface).Error
	row.InterfaceName = iface
	view := openvpnToView(*row)
	return &view, nil
}

func (s *OpenVPNOutboundService) Update(id int, req OpenVPNOutboundRequest) (*OpenVPNOutboundView, error) {
	if id <= 0 {
		return nil, errors.New("invalid id")
	}
	tag := strings.TrimSpace(req.Tag)
	if !openvpnTagRegex.MatchString(tag) {
		return nil, errors.New("tag must be 1-48 chars (letters, numbers, -, _)")
	}
	if _, err := SanitizeOVPNConfig(req.ConfigOVPN, openvpnInterfaceName(id), ""); err != nil {
		return nil, err
	}
	db := database.GetDB()
	var existing model.OpenVPNOutbound
	if err := db.Where("id = ?", id).First(&existing).Error; err != nil {
		return nil, err
	}
	nextPass := existing.Password
	if req.ClearPassword {
		nextPass = ""
	} else if req.Password != "" {
		nextPass = req.Password
	}
	if err := db.Model(&model.OpenVPNOutbound{}).Where("id = ?", id).Updates(map[string]any{
		"tag":         tag,
		"remark":      strings.TrimSpace(req.Remark),
		"enabled":     req.Enabled,
		"config_ovpn": strings.TrimSpace(req.ConfigOVPN),
		"username":    strings.TrimSpace(req.Username),
		"password":    nextPass,
	}).Error; err != nil {
		return nil, err
	}
	_ = db.Where("id = ?", id).First(&existing).Error
	view := openvpnToView(existing)
	return &view, nil
}

func (s *OpenVPNOutboundService) Delete(id int) error {
	if id <= 0 {
		return errors.New("invalid id")
	}
	_ = s.Stop(id)
	db := database.GetDB()
	var row model.OpenVPNOutbound
	if err := db.Where("id = ?", id).First(&row).Error; err != nil {
		return err
	}
	if tpl, err := s.settingService.GetXrayConfigTemplate(); err == nil {
		if updated, rErr := RemoveOpenVPNXrayOutbound(tpl, row.Tag); rErr == nil && updated != tpl {
			_ = s.settingService.SaveXrayConfigTemplate(updated)
			(&XrayService{}).SetToNeedRestart()
		}
	}
	_ = os.Remove(filepath.Join(openvpnConfigDir, fmt.Sprintf("ovpn-%d.ovpn", id)))
	_ = os.Remove(filepath.Join(openvpnConfigDir, fmt.Sprintf("ovpn-%d.auth", id)))
	return db.Where("id = ?", id).Delete(&model.OpenVPNOutbound{}).Error
}

func waitForTunIPv4(ifaceName string, timeout time.Duration) (string, error) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		iface, err := net.InterfaceByName(ifaceName)
		if err == nil {
			addrs, addrErr := iface.Addrs()
			if addrErr == nil {
				for _, addr := range addrs {
					if ipNet, ok := addr.(*net.IPNet); ok {
						if ip4 := ipNet.IP.To4(); ip4 != nil {
							return ip4.String(), nil
						}
					}
				}
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	return "", fmt.Errorf("timed out waiting for IPv4 address on interface %s", ifaceName)
}

func applyPolicyRouting(iface, tunIP string, table int) error {
	tableStr := strconv.Itoa(table)
	if out, err := exec.Command("ip", "route", "replace", "default", "dev", iface, "table", tableStr).CombinedOutput(); err != nil {
		return fmt.Errorf("ip route replace failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	_ = exec.Command("ip", "rule", "del", "from", tunIP+"/32", "table", tableStr).Run()
	if out, err := exec.Command("ip", "rule", "add", "from", tunIP+"/32", "table", tableStr).CombinedOutput(); err != nil {
		return fmt.Errorf("ip rule add failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func removePolicyRouting(tunIP string, table int) {
	tableStr := strconv.Itoa(table)
	if strings.TrimSpace(tunIP) != "" {
		_ = exec.Command("ip", "rule", "del", "from", tunIP+"/32", "table", tableStr).Run()
	}
	_ = exec.Command("ip", "route", "flush", "table", tableStr).Run()
}

func (s *OpenVPNOutboundService) Start(id int) (*OpenVPNOutboundView, error) {
	if _, err := exec.LookPath("openvpn"); err != nil {
		return nil, errors.New("openvpn binary is not installed on this server (install with: apt-get install -y openvpn)")
	}
	db := database.GetDB()
	var row model.OpenVPNOutbound
	if err := db.Where("id = ?", id).First(&row).Error; err != nil {
		return nil, err
	}
	_ = s.Stop(id)

	if err := os.MkdirAll(openvpnConfigDir, 0o700); err != nil {
		return nil, err
	}
	iface := openvpnInterfaceName(row.Id)
	authPath := ""
	if strings.TrimSpace(row.Username) != "" || row.Password != "" {
		authPath = filepath.Join(openvpnConfigDir, fmt.Sprintf("ovpn-%d.auth", row.Id))
		creds := strings.TrimSpace(row.Username) + "\n" + row.Password + "\n"
		if err := os.WriteFile(authPath, []byte(creds), 0o600); err != nil {
			return nil, err
		}
	}
	sanitized, err := SanitizeOVPNConfig(row.ConfigOVPN, iface, authPath)
	if err != nil {
		_ = db.Model(&model.OpenVPNOutbound{}).Where("id = ?", id).Updates(map[string]any{"status": "error", "last_error": err.Error()}).Error
		return nil, err
	}
	cfgPath := filepath.Join(openvpnConfigDir, fmt.Sprintf("ovpn-%d.ovpn", row.Id))
	if err := os.WriteFile(cfgPath, []byte(sanitized), 0o600); err != nil {
		return nil, err
	}

	_ = db.Model(&model.OpenVPNOutbound{}).Where("id = ?", id).Updates(map[string]any{
		"interface_name": iface,
		"status":         "starting",
		"last_error":     "",
	}).Error

	cmd := exec.Command("openvpn", "--config", cfgPath)
	if err := cmd.Start(); err != nil {
		_ = db.Model(&model.OpenVPNOutbound{}).Where("id = ?", id).Updates(map[string]any{"status": "error", "last_error": err.Error()}).Error
		return nil, err
	}

	openvpnMu.Lock()
	openvpnProcesses[id] = cmd
	openvpnMu.Unlock()

	go func() {
		waitErr := cmd.Wait()
		openvpnMu.Lock()
		if openvpnProcesses[id] == cmd {
			delete(openvpnProcesses, id)
		}
		openvpnMu.Unlock()
		if waitErr != nil {
			_ = database.GetDB().Model(&model.OpenVPNOutbound{}).Where("id = ? AND status = ?", id, "running").
				Updates(map[string]any{"status": "error", "last_error": waitErr.Error()}).Error
		}
	}()

	tunIP, err := waitForTunIPv4(iface, 15*time.Second)
	if err != nil {
		_ = s.Stop(id)
		_ = db.Model(&model.OpenVPNOutbound{}).Where("id = ?", id).Updates(map[string]any{"status": "error", "last_error": err.Error()}).Error
		return nil, err
	}
	if err := applyPolicyRouting(iface, tunIP, openvpnRouteTable(row.Id)); err != nil {
		_ = s.Stop(id)
		_ = db.Model(&model.OpenVPNOutbound{}).Where("id = ?", id).Updates(map[string]any{"status": "error", "last_error": err.Error()}).Error
		return nil, err
	}

	tpl, err := s.settingService.GetXrayConfigTemplate()
	if err == nil {
		if updated, uErr := UpsertOpenVPNXrayOutbound(tpl, row.Tag, iface, tunIP); uErr == nil {
			_ = s.settingService.SaveXrayConfigTemplate(updated)
			(&XrayService{}).SetToNeedRestart()
		}
	}

	_ = db.Model(&model.OpenVPNOutbound{}).Where("id = ?", id).Updates(map[string]any{
		"interface_name": iface,
		"tun_ip":         tunIP,
		"status":         "running",
		"last_error":     "",
	}).Error
	_ = db.Where("id = ?", id).First(&row).Error
	view := openvpnToView(row)
	return &view, nil
}

func (s *OpenVPNOutboundService) Stop(id int) error {
	openvpnMu.Lock()
	cmd := openvpnProcesses[id]
	delete(openvpnProcesses, id)
	openvpnMu.Unlock()

	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}

	db := database.GetDB()
	if db == nil {
		return nil
	}
	var row model.OpenVPNOutbound
	if err := db.Where("id = ?", id).First(&row).Error; err == nil {
		removePolicyRouting(row.TunIP, openvpnRouteTable(id))
		_ = db.Model(&model.OpenVPNOutbound{}).Where("id = ?", id).Updates(map[string]any{
			"status": "stopped",
			"tun_ip": "",
		}).Error
	}
	return nil
}

func (s *OpenVPNOutboundService) StartAllEnabled() {
	db := database.GetDB()
	if db == nil {
		return
	}
	var rows []model.OpenVPNOutbound
	if err := db.Where("enabled = ?", true).Find(&rows).Error; err != nil {
		return
	}
	for _, r := range rows {
		if _, err := s.Start(r.Id); err != nil {
			logger.Warningf("OpenVPN outbound %s failed to auto-start: %v", r.Tag, err)
		}
	}
}

func (s *OpenVPNOutboundService) StopAll() {
	openvpnMu.Lock()
	ids := make([]int, 0, len(openvpnProcesses))
	for id := range openvpnProcesses {
		ids = append(ids, id)
	}
	openvpnMu.Unlock()
	for _, id := range ids {
		_ = s.Stop(id)
	}
}
