package service

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

type AuditLogService struct {
	settingService SettingService
}

func (s *AuditLogService) telegramBotConfig() (token string, chatIDs []string) {
	t, err := s.settingService.getString(settingAutoBackupBotToken)
	if err != nil {
		return "", nil
	}
	rawIDs, err := s.settingService.getString(settingAutoBackupChatId)
	if err != nil {
		return "", nil
	}
	t = strings.TrimSpace(t)
	if t == "" {
		return "", nil
	}
	ids, err := parseAutoBackupChatIDs(rawIDs)
	if err != nil || len(ids) == 0 {
		return "", nil
	}
	return t, ids
}

// IsAuditLogActive returns true ONLY when a Telegram bot token and admin chat ID
// are configured. Otherwise audit logging is completely disabled.
func (s *AuditLogService) IsAuditLogActive() bool {
	token, ids := s.telegramBotConfig()
	return token != "" && len(ids) > 0
}

// Record stores an audit log entry ONLY when the Telegram bot is configured.
// When disabled, it returns immediately with zero DB writes.
func (s *AuditLogService) Record(actor *model.User, action, target, details string) {
	if !s.IsAuditLogActive() {
		return
	}
	db := database.GetDB()
	if db == nil {
		return
	}
	adminID := 0
	username := "system"
	if actor != nil {
		adminID = actor.Id
		if strings.TrimSpace(actor.Username) != "" {
			username = actor.Username
		}
	}
	_ = db.Create(&model.AdminAuditLog{
		AdminId:       adminID,
		AdminUsername: username,
		Action:        strings.TrimSpace(action),
		Target:        strings.TrimSpace(target),
		Details:       strings.TrimSpace(details),
		SentAt:        0,
	}).Error
}

func (s *AuditLogService) ListLogs(limit int) ([]model.AdminAuditLog, bool, error) {
	active := s.IsAuditLogActive()
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	db := database.GetDB()
	if db == nil {
		return []model.AdminAuditLog{}, active, nil
	}
	var rows []model.AdminAuditLog
	if err := db.Order("id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, active, err
	}
	return rows, active, nil
}

// ExportAndSendToTelegram sends all unsent audit logs as a clean UTF-8 report
// file to the configured Telegram bot chat IDs and marks them as sent.
func (s *AuditLogService) ExportAndSendToTelegram() (int, error) {
	token, chatIDs := s.telegramBotConfig()
	if token == "" || len(chatIDs) == 0 {
		return 0, errors.New("audit log is disabled because no Telegram bot is configured")
	}
	db := database.GetDB()
	if db == nil {
		return 0, errors.New("database is not initialized")
	}
	var rows []model.AdminAuditLog
	if err := db.Where("sent_at = 0").Order("id ASC").Limit(2000).Find(&rows).Error; err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}

	var b strings.Builder
	b.WriteString("KashiNet Panel — Reseller Audit Log\n")
	b.WriteString("Generated: " + time.Now().Format("2006-01-02 15:04:05") + "\n")
	b.WriteString(strings.Repeat("-", 60) + "\n")
	ids := make([]int, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.Id)
		ts := time.UnixMilli(r.CreatedAt).Format("2006-01-02 15:04:05")
		fmt.Fprintf(&b, "[%s] admin=%s(#%d) action=%s target=%s %s\n",
			ts, r.AdminUsername, r.AdminId, r.Action, r.Target, r.Details)
	}

	tmpDir, err := os.MkdirTemp("", "kashinet-audit-*")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(tmpDir)

	filePath := filepath.Join(tmpDir, fmt.Sprintf("kashinet-audit-%s.txt", time.Now().Format("20060102_150405")))
	if err := os.WriteFile(filePath, []byte(b.String()), 0o600); err != nil {
		return 0, err
	}

	caption := fmt.Sprintf("📝 KashiNet Audit Log\nEntries: %d\nTime: %s", len(rows), time.Now().Format("2006-01-02 15:04:05"))
	for _, cid := range chatIDs {
		if err := sendTelegramDocument(token, cid, filePath, caption); err != nil {
			return 0, err
		}
	}

	nowMs := time.Now().UnixMilli()
	_ = db.Model(&model.AdminAuditLog{}).Where("id IN ?", ids).Update("sent_at", nowMs).Error
	return len(rows), nil
}
