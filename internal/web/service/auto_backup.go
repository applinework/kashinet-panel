package service

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
)

const (
	settingAutoBackupEnable        = "autoBackupEnable"
	settingAutoBackupBotToken      = "autoBackupBotToken"
	settingAutoBackupChatId        = "autoBackupChatId"
	settingAutoBackupIntervalHours = "autoBackupIntervalHours"
	settingAutoBackupLastRun       = "autoBackupLastRun"
	settingAutoBackupLastStatus    = "autoBackupLastStatus"
	settingAutoBackupLastError     = "autoBackupLastError"
)

type AutoBackupService struct {
	settingService SettingService
}

type AutoBackupConfigView struct {
	Enabled        bool   `json:"enabled"`
	HasBotToken    bool   `json:"hasBotToken"`
	BotTokenMasked string `json:"botTokenMasked"`
	ChatId         string `json:"chatId"`
	IntervalHours  int    `json:"intervalHours"`
	LastRunAt      int64  `json:"lastRunAt"`
	LastStatus     string `json:"lastStatus"`
	LastError      string `json:"lastError"`
}

type AutoBackupSaveRequest struct {
	Enabled       bool   `json:"enabled"`
	BotToken      string `json:"botToken"`
	ClearBotToken bool   `json:"clearBotToken"`
	ChatId        string `json:"chatId"`
	IntervalHours int    `json:"intervalHours"`
}

type AutoBackupSummary struct {
	AdminsCount  int64 `json:"adminsCount"`
	ClientsCount int64 `json:"clientsCount"`
	InboundsCount int64 `json:"inboundsCount"`
	FullSize     int64 `json:"fullSize"`
	StandardSize int64 `json:"standardSize"`
}

type AutoBackupRunResult struct {
	SentAt   int64             `json:"sentAt"`
	ChatIds  []string          `json:"chatIds"`
	Summary  AutoBackupSummary `json:"summary"`
	FullFile string            `json:"fullFile"`
	StdFile  string            `json:"stdFile"`
}

func maskTelegramToken(token string) string {
	t := strings.TrimSpace(token)
	if t == "" {
		return ""
	}
	if len(t) <= 10 {
		return "****"
	}
	return t[:6] + "..." + t[len(t)-4:]
}

func parseAutoBackupChatIDs(raw string) ([]string, error) {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, p := range parts {
		id := strings.TrimSpace(p)
		if id == "" {
			continue
		}
		if _, err := strconv.ParseInt(id, 10, 64); err != nil {
			return nil, fmt.Errorf("invalid numeric Telegram chat ID: %q", id)
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out, nil
}

func (s *AutoBackupService) getRaw(key string) string {
	v, err := s.settingService.getString(key)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(v)
}

func (s *AutoBackupService) loadConfig() (enabled bool, token, chatId string, intervalHours int, lastRunAt int64, lastStatus, lastError string) {
	enabled = strings.EqualFold(s.getRaw(settingAutoBackupEnable), "true") || s.getRaw(settingAutoBackupEnable) == "1"
	token = s.getRaw(settingAutoBackupBotToken)
	chatId = s.getRaw(settingAutoBackupChatId)
	intervalHours = 6
	if raw := s.getRaw(settingAutoBackupIntervalHours); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 1 && n <= 720 {
			intervalHours = n
		}
	}
	if raw := s.getRaw(settingAutoBackupLastRun); raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
			lastRunAt = n
		}
	}
	lastStatus = s.getRaw(settingAutoBackupLastStatus)
	lastError = s.getRaw(settingAutoBackupLastError)
	return
}

func (s *AutoBackupService) GetConfigView() (*AutoBackupConfigView, error) {
	enabled, token, chatId, intervalHours, lastRunAt, lastStatus, lastError := s.loadConfig()
	return &AutoBackupConfigView{
		Enabled:        enabled,
		HasBotToken:    token != "",
		BotTokenMasked: maskTelegramToken(token),
		ChatId:         chatId,
		IntervalHours:  intervalHours,
		LastRunAt:      lastRunAt,
		LastStatus:     lastStatus,
		LastError:      lastError,
	}, nil
}

func (s *AutoBackupService) SaveConfig(req AutoBackupSaveRequest) (*AutoBackupConfigView, error) {
	interval := req.IntervalHours
	if interval < 1 {
		interval = 1
	}
	if interval > 720 {
		interval = 720
	}

	chatId := strings.TrimSpace(req.ChatId)
	if chatId != "" {
		ids, err := parseAutoBackupChatIDs(chatId)
		if err != nil {
			return nil, err
		}
		chatId = strings.Join(ids, ",")
	}

	existingToken := s.getRaw(settingAutoBackupBotToken)
	nextToken := existingToken
	if req.ClearBotToken {
		nextToken = ""
	} else if t := strings.TrimSpace(req.BotToken); t != "" {
		nextToken = t
	}

	if req.Enabled {
		if nextToken == "" {
			return nil, errors.New("telegram bot token is required when auto backup is enabled")
		}
		if chatId == "" {
			return nil, errors.New("admin numeric chat ID is required when auto backup is enabled")
		}
	}

	pairs := map[string]string{
		settingAutoBackupEnable:        strconv.FormatBool(req.Enabled),
		settingAutoBackupBotToken:      nextToken,
		settingAutoBackupChatId:        chatId,
		settingAutoBackupIntervalHours: strconv.Itoa(interval),
	}
	for k, v := range pairs {
		if err := s.settingService.saveSetting(k, v); err != nil {
			return nil, err
		}
	}
	return s.GetConfigView()
}

func (s *AutoBackupService) recordStatus(runAt int64, status, errMsg string) {
	_ = s.settingService.saveSetting(settingAutoBackupLastRun, strconv.FormatInt(runAt, 10))
	_ = s.settingService.saveSetting(settingAutoBackupLastStatus, status)
	_ = s.settingService.saveSetting(settingAutoBackupLastError, errMsg)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func sqliteTableExists(db *sql.DB, table string) bool {
	var name string
	err := db.QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&name)
	return err == nil && name == table
}

func sqliteColumnExists(db *sql.DB, table, column string) bool {
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return false
		}
		if name == column {
			return true
		}
	}
	return false
}

func sqliteQuickCheck(db *sql.DB) error {
	var result string
	if err := db.QueryRow(`PRAGMA quick_check`).Scan(&result); err != nil {
		return fmt.Errorf("sqlite quick_check failed: %w", err)
	}
	if !strings.EqualFold(strings.TrimSpace(result), "ok") {
		return fmt.Errorf("sqlite quick_check returned: %s", result)
	}
	return nil
}

func sqliteCount(db *sql.DB, table string) int64 {
	if !sqliteTableExists(db, table) {
		return 0
	}
	var c int64
	_ = db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&c)
	return c
}

// BuildDualBackups creates two verified SQLite snapshots in tmpDir:
// 1. fullPath: complete KashiNet snapshot (admins, roles, resellers, clients, inbounds, nodes, settings)
// 2. standardPath: vanilla 3x-ui / x-ui compatible snapshot (primary owner only, all clients & inbounds preserved)
func (s *AutoBackupService) BuildDualBackups(tmpDir string) (fullPath string, standardPath string, summary AutoBackupSummary, err error) {
	if database.IsPostgres() {
		return "", "", summary, errors.New("automatic dual SQLite backup is currently supported for SQLite panels only")
	}

	ts := time.Now().Format("20060102_150405")
	fullPath = filepath.Join(tmpDir, fmt.Sprintf("kashinet-full-%s.db", ts))
	standardPath = filepath.Join(tmpDir, fmt.Sprintf("x-ui-standard-%s.db", ts))

	if err = database.BackupSQLite(fullPath); err != nil {
		return "", "", summary, fmt.Errorf("create full SQLite backup: %w", err)
	}

	fullDB, err := sql.Open("sqlite3", fullPath)
	if err != nil {
		return "", "", summary, fmt.Errorf("open full backup for verification: %w", err)
	}
	if err = sqliteQuickCheck(fullDB); err != nil {
		_ = fullDB.Close()
		return "", "", summary, fmt.Errorf("full backup verification failed: %w", err)
	}
	summary.AdminsCount = sqliteCount(fullDB, "users")
	summary.ClientsCount = sqliteCount(fullDB, "clients")
	summary.InboundsCount = sqliteCount(fullDB, "inbounds")
	_ = fullDB.Close()

	if err = copyFile(fullPath, standardPath); err != nil {
		return "", "", summary, fmt.Errorf("copy full backup to standard snapshot: %w", err)
	}

	stdDB, err := sql.Open("sqlite3", standardPath)
	if err != nil {
		return "", "", summary, fmt.Errorf("open standard backup: %w", err)
	}
	defer stdDB.Close()

	ownerID := 0
	if sqliteTableExists(stdDB, "users") {
		if sqliteTableExists(stdDB, "admin_roles") && sqliteColumnExists(stdDB, "users", "role_id") {
			_ = stdDB.QueryRow(`SELECT u.id FROM users u JOIN admin_roles r ON r.id = u.role_id WHERE r.owner_role = 1 ORDER BY u.id ASC LIMIT 1`).Scan(&ownerID)
		}
		if ownerID <= 0 {
			_ = stdDB.QueryRow(`SELECT id FROM users ORDER BY id ASC LIMIT 1`).Scan(&ownerID)
		}
		if ownerID > 0 {
			if _, err = stdDB.Exec(`DELETE FROM users WHERE id <> ?`, ownerID); err != nil {
				return "", "", summary, fmt.Errorf("normalize standard users table: %w", err)
			}
		}
	}

	if sqliteTableExists(stdDB, "admin_roles") {
		if _, err = stdDB.Exec(`DROP TABLE IF EXISTS admin_roles`); err != nil {
			return "", "", summary, fmt.Errorf("drop admin_roles from standard backup: %w", err)
		}
	}

	if sqliteTableExists(stdDB, "api_tokens") && sqliteColumnExists(stdDB, "api_tokens", "kind") {
		if _, err = stdDB.Exec(`DELETE FROM api_tokens WHERE kind = 'delegated'`); err != nil {
			return "", "", summary, fmt.Errorf("remove delegated tokens from standard backup: %w", err)
		}
	}

	if _, err = stdDB.Exec(`VACUUM`); err != nil {
		return "", "", summary, fmt.Errorf("vacuum standard backup: %w", err)
	}
	if err = sqliteQuickCheck(stdDB); err != nil {
		return "", "", summary, fmt.Errorf("standard backup verification failed: %w", err)
	}

	if st, statErr := os.Stat(fullPath); statErr == nil {
		summary.FullSize = st.Size()
	}
	if st, statErr := os.Stat(standardPath); statErr == nil {
		summary.StandardSize = st.Size()
	}
	return fullPath, standardPath, summary, nil
}

func sendTelegramDocument(botToken, chatID, filePath, caption string) error {
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("chat_id", chatID); err != nil {
		return err
	}
	if caption != "" {
		if err := writer.WriteField("caption", caption); err != nil {
			return err
		}
	}
	part, err := writer.CreateFormFile("document", filepath.Base(filePath))
	if err != nil {
		return err
	}
	if _, err := io.Copy(part, f); err != nil {
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}

	url := fmt.Sprintf("https://api.telegram.org/bot%s/sendDocument", botToken)
	req, err := http.NewRequest(http.MethodPost, url, &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())

	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("telegram API returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	return nil
}

func (s *AutoBackupService) SendBackupsNow() (*AutoBackupRunResult, error) {
	now := time.Now()
	_, token, chatIdRaw, _, _, _, _ := s.loadConfig()
	if token == "" {
		err := errors.New("telegram bot token is not configured")
		s.recordStatus(now.Unix(), "error", err.Error())
		return nil, err
	}
	chatIDs, err := parseAutoBackupChatIDs(chatIdRaw)
	if err != nil || len(chatIDs) == 0 {
		if err == nil {
			err = errors.New("admin numeric chat ID is not configured")
		}
		s.recordStatus(now.Unix(), "error", err.Error())
		return nil, err
	}

	tmpDir, err := os.MkdirTemp("", "kashinet-autobackup-*")
	if err != nil {
		s.recordStatus(now.Unix(), "error", err.Error())
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	fullPath, stdPath, summary, err := s.BuildDualBackups(tmpDir)
	if err != nil {
		s.recordStatus(now.Unix(), "error", err.Error())
		return nil, err
	}

	host, _ := os.Hostname()
	if host == "" {
		host = "server"
	}
	tsStr := now.Format("2006-01-02 15:04:05")

	fullCaption := fmt.Sprintf(
		"📦 KashiNet Panel — FULL Backup\n🖥 Host: %s\n🕒 Time: %s\n👥 Admins: %d | Clients: %d | Inbounds: %d\n✅ Includes all admins, roles, resellers, users & inbounds",
		host, tsStr, summary.AdminsCount, summary.ClientsCount, summary.InboundsCount,
	)
	stdCaption := fmt.Sprintf(
		"📦 KashiNet Panel — Standard 3x-ui / x-ui Backup\n🖥 Host: %s\n🕒 Time: %s\n👤 Clients: %d | Inbounds: %d\n✅ Compatible with standard 3x-ui / x-ui panels",
		host, tsStr, summary.ClientsCount, summary.InboundsCount,
	)

	var sendErr error
	for _, cid := range chatIDs {
		if err := sendTelegramDocument(token, cid, fullPath, fullCaption); err != nil {
			sendErr = fmt.Errorf("send full backup to %s: %w", cid, err)
			break
		}
		if err := sendTelegramDocument(token, cid, stdPath, stdCaption); err != nil {
			sendErr = fmt.Errorf("send standard backup to %s: %w", cid, err)
			break
		}
	}
	if sendErr != nil {
		s.recordStatus(now.Unix(), "error", sendErr.Error())
		return nil, sendErr
	}

	s.recordStatus(now.Unix(), "success", "")
	return &AutoBackupRunResult{
		SentAt:   now.Unix(),
		ChatIds:  chatIDs,
		Summary:  summary,
		FullFile: filepath.Base(fullPath),
		StdFile:  filepath.Base(stdPath),
	}, nil
}

func (s *AutoBackupService) RunIfDue() error {
	enabled, token, chatIdRaw, intervalHours, lastRunAt, _, _ := s.loadConfig()
	if !enabled || token == "" || chatIdRaw == "" {
		return nil
	}
	if lastRunAt > 0 && time.Now().Unix()-lastRunAt < int64(intervalHours)*3600 {
		return nil
	}
	_, err := s.SendBackupsNow()
	if err != nil {
		logger.Warning("auto backup job failed:", err)
	}
	auditSvc := &AuditLogService{}
	if auditSvc.IsAuditLogActive() {
		if _, auditErr := auditSvc.ExportAndSendToTelegram(); auditErr != nil {
			logger.Warning("audit log export to telegram failed:", auditErr)
		}
	}
	return err
}
