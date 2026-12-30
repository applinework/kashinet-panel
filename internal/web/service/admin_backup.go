package service

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var safeBackupNameRe = regexp.MustCompile(`[^a-zA-Z0-9_\-.]`)

var sensitiveBackupSettingKeys = []string{
	"tgBotToken", "tgBotChatId", "tgBotEnable", "tgBotProxy", "tgBotAPIServer",
	"secret", "webCertFile", "webKeyFile", "subCertFile", "subKeyFile",
	"panelGuid", "twoFactorEnable", "twoFactorSecret",
	"ldapEnable", "ldapHost", "ldapPort", "ldapBindDN", "ldapBindPass", "ldapBaseDN",
	"discordWebhook", "discordEnable",
	"wechatCorpId", "wechatAgentId", "wechatSecret", "wechatEnable",
	"emailHost", "emailUser", "emailPass", "emailEnable",
	"nodeCaCert", "nodeCaKey", "nodeClientCert", "nodeClientKey",
	"subDomain", "webDomain",
}

var wipedBackupTables = []string{
	"nodes",
	"node_client_traffics",
	"node_client_ips",
	"node_pending_resets",
	"api_tokens",
	"outbound_traffics",
	"outbound_subscriptions",
	"host_tombstones",
	"tuic_traffic_receipts",
	"xray_traffic_receipts",
	"admin_wallet_transactions",
	"admin_audit_logs",
	"sub_balancers",
}

// ExportAdminDB builds a standalone SQLite backup containing only adminID's
// clients, traffic, used/allowed inbounds (sanitized), and owner-promoted user row.
func (s *ServerService) ExportAdminDB(adminID int) ([]byte, string, error) {
	if adminID <= 0 {
		return nil, "", fmt.Errorf("invalid admin id")
	}

	liveDB := database.GetDB()
	if liveDB == nil {
		return nil, "", fmt.Errorf("database is not initialized")
	}

	var targetUser model.User
	if err := liveDB.Where("id = ?", adminID).First(&targetUser).Error; err != nil {
		return nil, "", fmt.Errorf("admin not found: %w", err)
	}

	var role model.AdminRole
	if targetUser.RoleId > 0 {
		_ = liveDB.Where("id = ?", targetUser.RoleId).First(&role).Error
	}

	tmpDir, err := os.MkdirTemp("", "x-ui-admin-backup-")
	if err != nil {
		return nil, "", err
	}
	defer os.RemoveAll(tmpDir)

	tmpPath := filepath.Join(tmpDir, "admin-backup.db")
	if database.IsPostgres() {
		err = database.ExportPostgresToSQLite(config.GetDBDSN(), tmpPath)
	} else {
		err = database.BackupSQLite(tmpPath)
	}
	if err != nil {
		return nil, "", err
	}

	tmpDB, err := gorm.Open(sqlite.Open(tmpPath), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		return nil, "", err
	}
	sqlDB, err := tmpDB.DB()
	if err != nil {
		return nil, "", err
	}
	defer sqlDB.Close()

	if err := pruneAdminBackupDB(tmpDB, &targetUser, &role); err != nil {
		return nil, "", err
	}
	// VACUUM must run outside a transaction to erase freed pages from the file bytes.
	if err := tmpDB.Exec("VACUUM;").Error; err != nil {
		return nil, "", err
	}
	if err := sqlDB.Close(); err != nil {
		return nil, "", err
	}

	data, err := os.ReadFile(tmpPath)
	if err != nil {
		return nil, "", err
	}
	safeName := safeBackupNameRe.ReplaceAllString(strings.TrimSpace(targetUser.Username), "_")
	if safeName == "" {
		safeName = fmt.Sprintf("admin-%d", targetUser.Id)
	}
	filename := fmt.Sprintf("kashinet-backup-%s_%s.db", safeName, time.Now().Format("2006-01-02_150405"))
	return data, filename, nil
}

func pruneAdminBackupDB(tmpDB *gorm.DB, targetUser *model.User, role *model.AdminRole) error {
	return tmpDB.Transaction(func(tx *gorm.DB) error {
		isOwner := role != nil && role.OwnerRole

		var clients []model.ClientRecord
		cq := tx.Model(&model.ClientRecord{})
		if isOwner {
			cq = cq.Where("owner_admin_id = ? OR owner_admin_id = 0", targetUser.Id)
		} else {
			cq = cq.Where("owner_admin_id = ?", targetUser.Id)
		}
		if err := cq.Find(&clients).Error; err != nil {
			return err
		}

		clientIDs := make([]int, 0, len(clients))
		clientEmails := make([]string, 0, len(clients))
		clientSubIDs := make([]string, 0, len(clients))
		clientGroups := make(map[string]struct{})
		clientEmailSet := make(map[string]struct{}, len(clients))

		for _, c := range clients {
			if IsHiddenClientEmail(c.Email) {
				continue
			}
			clientIDs = append(clientIDs, c.Id)
			clientEmails = append(clientEmails, c.Email)
			clientEmailSet[strings.ToLower(strings.TrimSpace(c.Email))] = struct{}{}
			if sub := strings.TrimSpace(c.SubID); sub != "" {
				clientSubIDs = append(clientSubIDs, sub)
			}
			if g := strings.TrimSpace(c.Group); g != "" {
				clientGroups[g] = struct{}{}
			}
		}

		keptInboundSet := make(map[int]struct{})
		if len(clientIDs) > 0 && tx.Migrator().HasTable("client_inbounds") {
			var usedIDs []int
			if err := tx.Table("client_inbounds").Where("client_id IN ?", clientIDs).Pluck("inbound_id", &usedIDs).Error; err != nil {
				return err
			}
			for _, id := range usedIDs {
				if id > 0 {
					keptInboundSet[id] = struct{}{}
				}
			}
		}
		if role != nil && strings.TrimSpace(role.AccessJSON) != "" {
			var access any
			if err := json.Unmarshal([]byte(role.AccessJSON), &access); err == nil {
				for _, id := range ExtractAllowedInboundIDsFromAccess(access) {
					if id > 0 {
						keptInboundSet[id] = struct{}{}
					}
				}
			}
		}
		keptInboundIDs := make([]int, 0, len(keptInboundSet))
		for id := range keptInboundSet {
			keptInboundIDs = append(keptInboundIDs, id)
		}

		if err := deleteNotInInt(tx, "clients", "id", clientIDs); err != nil {
			return err
		}
		if len(clientIDs) > 0 {
			if err := tx.Table("clients").Where("id IN ?", clientIDs).Updates(map[string]any{
				"owner_admin_id":             targetUser.Id,
				"created_by_admin_id":        targetUser.Id,
				"disabled_by_owner_admin_id": 0,
			}).Error; err != nil {
				return err
			}
		}
		if err := deleteNotInInt(tx, "client_inbounds", "client_id", clientIDs); err != nil {
			return err
		}
		if err := deleteNotInString(tx, "client_traffics", "email", clientEmails); err != nil {
			return err
		}
		if err := deleteNotInString(tx, "client_global_traffics", "email", clientEmails); err != nil {
			return err
		}
		if err := deleteNotInString(tx, "client_traffic_windows", "email", clientEmails); err != nil {
			return err
		}
		if err := deleteNotInString(tx, "inbound_client_ips", "client_email", clientEmails); err != nil {
			return err
		}
		if err := deleteNotInString(tx, "client_hwids", "sub_id", clientSubIDs); err != nil {
			return err
		}
		if err := deleteNotInInt(tx, "client_external_links", "client_id", clientIDs); err != nil {
			return err
		}
		if err := deleteNotInString(tx, "client_change_logs", "email", clientEmails); err != nil {
			return err
		}

		if err := deleteNotInInt(tx, "inbounds", "id", keptInboundIDs); err != nil {
			return err
		}
		if len(keptInboundIDs) > 0 {
			var inbounds []model.Inbound
			if err := tx.Find(&inbounds).Error; err != nil {
				return err
			}
			for _, inb := range inbounds {
				sanitizedSettings := filterInboundSettingsClients(inb.Settings, clientEmailSet)
				var sums struct {
					Up   int64
					Down int64
				}
				if tx.Migrator().HasTable("client_traffics") {
					_ = tx.Table("client_traffics").
						Select("COALESCE(SUM(up), 0) AS up, COALESCE(SUM(down), 0) AS down").
						Where("inbound_id = ?", inb.Id).
						Scan(&sums).Error
				}
				if err := tx.Table("inbounds").Where("id = ?", inb.Id).Updates(map[string]any{
					"settings":         sanitizedSettings,
					"up":               sums.Up,
					"down":             sums.Down,
					"node_id":          nil,
					"origin_node_guid": "",
					"user_id":          targetUser.Id,
				}).Error; err != nil {
					return err
				}
			}
		}

		if err := deleteNotInInt(tx, "hosts", "inbound_id", keptInboundIDs); err != nil {
			return err
		}
		if tx.Migrator().HasTable("inbound_fallbacks") {
			if len(keptInboundIDs) == 0 {
				if err := tx.Exec("DELETE FROM inbound_fallbacks").Error; err != nil {
					return err
				}
			} else if err := tx.Exec(
				"DELETE FROM inbound_fallbacks WHERE master_id NOT IN ? OR child_id NOT IN ?",
				keptInboundIDs, keptInboundIDs,
			).Error; err != nil {
				return err
			}
		}

		groupNames := make([]string, 0, len(clientGroups))
		for g := range clientGroups {
			groupNames = append(groupNames, g)
		}
		if err := deleteNotInString(tx, "client_groups", "name", groupNames); err != nil {
			return err
		}
		if tx.Migrator().HasTable("host_group_client_groups") {
			if err := tx.Exec("DELETE FROM host_group_client_groups").Error; err != nil {
				return err
			}
		}

		if !tx.Migrator().HasTable(&model.AdminRole{}) {
			if err := tx.AutoMigrate(&model.AdminRole{}); err != nil {
				return err
			}
		}
		var ownerRole model.AdminRole
		if err := tx.Where("slug = ? OR owner_role = ?", model.AdminRoleSlugOwner, true).Order("id ASC").First(&ownerRole).Error; err != nil {
			defaults := model.DefaultAdminRoles()
			for i := range defaults {
				if err := tx.Create(&defaults[i]).Error; err != nil {
					return err
				}
			}
			if err := tx.Where("slug = ? OR owner_role = ?", model.AdminRoleSlugOwner, true).Order("id ASC").First(&ownerRole).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("id <> ?", targetUser.Id).Delete(&model.User{}).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.User{}).Where("id = ?", targetUser.Id).Updates(map[string]any{
			"role_id":             ownerRole.Id,
			"status":              model.AdminStatusActive,
			"can_download_backup": false,
		}).Error; err != nil {
			return err
		}
		if err := tx.Where("built_in = ? AND owner_role = ?", false, false).Delete(&model.AdminRole{}).Error; err != nil {
			return err
		}

		if tx.Migrator().HasTable("settings") {
			if err := tx.Exec("DELETE FROM settings WHERE key IN ?", sensitiveBackupSettingKeys).Error; err != nil {
				return err
			}
		}
		for _, table := range wipedBackupTables {
			if tx.Migrator().HasTable(table) {
				if err := tx.Exec(`DELETE FROM "` + table + `"`).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func deleteNotInInt(tx *gorm.DB, table, column string, ids []int) error {
	if !tx.Migrator().HasTable(table) {
		return nil
	}
	if len(ids) == 0 {
		return tx.Exec(`DELETE FROM "` + table + `"`).Error
	}
	return tx.Exec(`DELETE FROM "`+table+`" WHERE "`+column+`" NOT IN ?`, ids).Error
}

func deleteNotInString(tx *gorm.DB, table, column string, vals []string) error {
	if !tx.Migrator().HasTable(table) {
		return nil
	}
	if len(vals) == 0 {
		return tx.Exec(`DELETE FROM "` + table + `"`).Error
	}
	return tx.Exec(`DELETE FROM "`+table+`" WHERE "`+column+`" NOT IN ?`, vals).Error
}

func filterInboundSettingsClients(raw string, allowedEmails map[string]struct{}) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return raw
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		return raw
	}
	changed := false
	for _, key := range []string{"clients", "peers"} {
		arr, ok := parsed[key].([]any)
		if !ok {
			continue
		}
		kept := make([]any, 0, len(arr))
		for _, item := range arr {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			email, _ := m["email"].(string)
			if _, exists := allowedEmails[strings.ToLower(strings.TrimSpace(email))]; exists {
				kept = append(kept, item)
			}
		}
		parsed[key] = kept
		changed = true
	}
	if !changed {
		return raw
	}
	out, err := json.Marshal(parsed)
	if err != nil {
		return raw
	}
	return string(out)
}
