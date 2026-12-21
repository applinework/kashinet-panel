package service

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// PasarGuardImportReport summarizes a completed PasarGuard migration into Kashinet Panel.
type PasarGuardImportReport struct {
	SourceType       string `json:"sourceType"`
	Mode             string `json:"mode"`
	RolesMatched     int    `json:"rolesMatched"`
	RolesInserted    int    `json:"rolesInserted"`
	AdminsInserted   int    `json:"adminsInserted"`
	AdminsSkipped    int    `json:"adminsSkipped"`
	GroupsInserted   int    `json:"groupsInserted"`
	UsersInserted    int    `json:"usersInserted"`
	UsersSkipped     int    `json:"usersSkipped"`
	OnHoldCount      int    `json:"onHoldCount"`
	SettingsMigrated int    `json:"settingsMigrated"`
}

type pgDataset struct {
	SourceType string
	Roles      []map[string]any
	Admins     []map[string]any
	Groups     []map[string]any
	Users      []map[string]any
	UserGroups []map[string]any
	Settings   []map[string]any
}

var pgWantedTables = map[string]bool{
	"public.admin_roles":              true,
	"public.admins":                   true,
	"public.groups":                   true,
	"public.users":                    true,
	"public.users_groups_association": true,
	"public.settings":                 true,
}

func pgDecodeCopyValue(raw string) any {
	if raw == `\N` {
		return nil
	}
	if !strings.ContainsRune(raw, '\\') {
		return raw
	}
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			b.WriteByte(raw[i])
			continue
		}
		i++
		if i >= len(raw) {
			b.WriteByte('\\')
			break
		}
		switch raw[i] {
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'v':
			b.WriteByte('\v')
		case '\\':
			b.WriteByte('\\')
		default:
			if raw[i] >= '0' && raw[i] <= '7' {
				oct := string(raw[i])
				if i+1 < len(raw) && raw[i+1] >= '0' && raw[i+1] <= '7' {
					i++
					oct += string(raw[i])
				}
				if i+1 < len(raw) && raw[i+1] >= '0' && raw[i+1] <= '7' {
					i++
					oct += string(raw[i])
				}
				if v, err := strconv.ParseInt(oct, 8, 32); err == nil {
					b.WriteByte(byte(v))
				}
			} else {
				b.WriteByte(raw[i])
			}
		}
	}
	return b.String()
}

func parsePasarGuardPgDump(filePath string) (*pgDataset, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	ds := &pgDataset{SourceType: "pg_dump"}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)

	var currentTable string
	var currentCols []string

	for scanner.Scan() {
		line := scanner.Text()
		if currentTable == "" {
			if !strings.HasPrefix(line, "COPY ") {
				continue
			}
			// Format: COPY public.table (col1, col2, ...) FROM stdin;
			openIdx := strings.IndexByte(line, '(')
			closeIdx := strings.IndexByte(line, ')')
			if openIdx < 0 || closeIdx <= openIdx {
				continue
			}
			tbl := strings.TrimSpace(line[len("COPY "):openIdx])
			if !pgWantedTables[tbl] {
				continue
			}
			currentTable = strings.TrimPrefix(tbl, "public.")
			rawCols := strings.Split(line[openIdx+1:closeIdx], ",")
			currentCols = make([]string, len(rawCols))
			for i, c := range rawCols {
				currentCols[i] = strings.Trim(strings.TrimSpace(c), `"`)
			}
			continue
		}

		if line == `\.` {
			currentTable = ""
			currentCols = nil
			continue
		}

		parts := strings.Split(line, "\t")
		row := make(map[string]any, len(currentCols))
		for i, col := range currentCols {
			if i < len(parts) {
				row[col] = pgDecodeCopyValue(parts[i])
			} else {
				row[col] = nil
			}
		}

		switch currentTable {
		case "admin_roles":
			ds.Roles = append(ds.Roles, row)
		case "admins":
			ds.Admins = append(ds.Admins, row)
		case "groups":
			ds.Groups = append(ds.Groups, row)
		case "users":
			ds.Users = append(ds.Users, row)
		case "users_groups_association":
			ds.UserGroups = append(ds.UserGroups, row)
		case "settings":
			ds.Settings = append(ds.Settings, row)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return ds, nil
}

func parsePasarGuardSQLite(filePath string) (*pgDataset, error) {
	sdb, err := gorm.Open(sqlite.Open(filePath+"?mode=ro"), &gorm.Config{})
	if err != nil {
		return nil, err
	}
	sqlDB, err := sdb.DB()
	if err == nil {
		defer sqlDB.Close()
	}

	ds := &pgDataset{SourceType: "sqlite"}
	load := func(table string, dst *[]map[string]any) {
		if !sdb.Migrator().HasTable(table) {
			return
		}
		var rows []map[string]any
		if err := sdb.Table(table).Find(&rows).Error; err == nil {
			*dst = rows
		}
	}
	load("admin_roles", &ds.Roles)
	load("admins", &ds.Admins)
	load("groups", &ds.Groups)
	load("users", &ds.Users)
	load("users_groups_association", &ds.UserGroups)
	load("settings", &ds.Settings)
	return ds, nil
}

func extractPasarGuardSource(file multipart.File, filename string) (kind string, extractedPath string, cleanup func(), err error) {
	tmpDir, err := os.MkdirTemp("", "kashinet-pg-import-*")
	if err != nil {
		return "", "", nil, err
	}
	cleanup = func() { _ = os.RemoveAll(tmpDir) }

	safeName := filepath.Base(filename)
	if safeName == "" || safeName == "." {
		safeName = "backup.zip"
	}
	uploadPath := filepath.Join(tmpDir, safeName)
	out, err := os.Create(uploadPath)
	if err != nil {
		cleanup()
		return "", "", nil, err
	}
	if _, err := io.Copy(out, file); err != nil {
		_ = out.Close()
		cleanup()
		return "", "", nil, err
	}
	_ = out.Close()

	lower := strings.ToLower(safeName)
	extractDir := filepath.Join(tmpDir, "extracted")
	_ = os.MkdirAll(extractDir, 0o755)

	switch {
	case strings.HasSuffix(lower, ".zip"):
		zr, err := zip.OpenReader(uploadPath)
		if err != nil {
			cleanup()
			return "", "", nil, fmt.Errorf("invalid zip archive: %w", err)
		}
		defer zr.Close()
		for _, zf := range zr.File {
			if zf.FileInfo().IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(zf.Name))
			if ext != ".sql" && ext != ".db" && ext != ".sqlite" && ext != ".sqlite3" {
				continue
			}
			dest := filepath.Clean(filepath.Join(extractDir, zf.Name))
			if !strings.HasPrefix(dest, filepath.Clean(extractDir)+string(os.PathSeparator)) {
				continue
			}
			_ = os.MkdirAll(filepath.Dir(dest), 0o755)
			rc, err := zf.Open()
			if err != nil {
				continue
			}
			w, err := os.Create(dest)
			if err == nil {
				_, _ = io.Copy(w, rc)
				_ = w.Close()
			}
			_ = rc.Close()
		}
	case strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz"):
		gf, err := os.Open(uploadPath)
		if err != nil {
			cleanup()
			return "", "", nil, err
		}
		defer gf.Close()
		gzr, err := gzip.NewReader(gf)
		if err != nil {
			cleanup()
			return "", "", nil, fmt.Errorf("invalid gzip archive: %w", err)
		}
		defer gzr.Close()
		tr := tar.NewReader(gzr)
		for {
			hdr, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				break
			}
			if hdr.Typeflag != tar.TypeReg {
				continue
			}
			ext := strings.ToLower(filepath.Ext(hdr.Name))
			if ext != ".sql" && ext != ".db" && ext != ".sqlite" && ext != ".sqlite3" {
				continue
			}
			dest := filepath.Clean(filepath.Join(extractDir, hdr.Name))
			if !strings.HasPrefix(dest, filepath.Clean(extractDir)+string(os.PathSeparator)) {
				continue
			}
			_ = os.MkdirAll(filepath.Dir(dest), 0o755)
			w, err := os.Create(dest)
			if err == nil {
				_, _ = io.Copy(w, tr)
				_ = w.Close()
			}
		}
	case strings.HasSuffix(lower, ".sql"):
		return "pg_dump", uploadPath, cleanup, nil
	case strings.HasSuffix(lower, ".db") || strings.HasSuffix(lower, ".sqlite") || strings.HasSuffix(lower, ".sqlite3"):
		return "sqlite", uploadPath, cleanup, nil
	default:
		cleanup()
		return "", "", nil, fmt.Errorf("unsupported backup format: %s (expected .zip, .tar.gz, .sql, .db, or .sqlite3)", safeName)
	}

	var db001, anySQL, anySQLite string
	_ = filepath.Walk(extractDir, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		base := strings.ToLower(info.Name())
		if base == "db-001.sql" && db001 == "" {
			db001 = p
		} else if strings.HasSuffix(base, ".sql") && anySQL == "" {
			anySQL = p
		} else if (strings.HasSuffix(base, ".sqlite3") || strings.HasSuffix(base, ".sqlite") || strings.HasSuffix(base, ".db")) && anySQLite == "" {
			anySQLite = p
		}
		return nil
	})

	switch {
	case db001 != "":
		return "pg_dump", db001, cleanup, nil
	case anySQL != "":
		return "pg_dump", anySQL, cleanup, nil
	case anySQLite != "":
		return "sqlite", anySQLite, cleanup, nil
	default:
		cleanup()
		return "", "", nil, fmt.Errorf("no PasarGuard .sql or .db/.sqlite3 file found inside archive")
	}
}

func pgStr(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func pgInt64(m map[string]any, key string) int64 {
	v, ok := m[key]
	if !ok || v == nil {
		return 0
	}
	switch t := v.(type) {
	case int64:
		return t
	case int:
		return int64(t)
	case float64:
		return int64(t)
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return 0
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return int64(f)
		}
	}
	return 0
}

func pgBool(m map[string]any, key string) bool {
	s := strings.ToLower(strings.TrimSpace(pgStr(m, key)))
	return s == "t" || s == "true" || s == "1" || s == "yes"
}

func pgTimeMs(v any, fallback int64) int64 {
	if v == nil {
		return fallback
	}
	switch t := v.(type) {
	case int64:
		if t > 1e12 {
			return t
		}
		return t * 1000
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return fallback
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			if n > 1e12 {
				return n
			}
			return n * 1000
		}
		for _, layout := range []string{
			time.RFC3339Nano,
			time.RFC3339,
			"2006-01-02 15:04:05.999999999-07:00",
			"2006-01-02 15:04:05.999999999-07",
			"2006-01-02 15:04:05-07",
			"2006-01-02 15:04:05",
		} {
			if parsed, err := time.Parse(layout, s); err == nil {
				return parsed.UnixMilli()
			}
		}
	}
	return fallback
}

func pgSlugifyRole(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "role"
	}
	return out
}

func deterministicPGUUID(seed string) string {
	sum := sha1.Sum([]byte(seed))
	sum[6] = (sum[6] & 0x0f) | 0x50
	sum[8] = (sum[8] & 0x3f) | 0x80
	h := hex.EncodeToString(sum[:16])
	return fmt.Sprintf("%s-%s-%s-%s-%s", h[0:8], h[8:12], h[12:16], h[16:20], h[20:32])
}

func deterministicPGAlnum(seed string, length int) string {
	const alpha = "abcdefghijklmnopqrstuvwxyz0123456789"
	sum := sha256.Sum256([]byte(seed))
	var b strings.Builder
	for i := 0; i < length; i++ {
		b.WriteByte(alpha[int(sum[i%len(sum)])%len(alpha)])
	}
	return b.String()
}

func computePasarGuardExpiryMs(pgUser map[string]any) int64 {
	status := strings.ToLower(strings.TrimSpace(pgStr(pgUser, "status")))
	onHoldDur := pgInt64(pgUser, "on_hold_expire_duration")
	if status == "on_hold" && onHoldDur > 0 {
		return -onHoldDur * 1000
	}
	if exp := pgTimeMs(pgUser["expire"], 0); exp > 0 {
		return exp
	}
	return 0
}

// ImportPasarGuardBackup migrates PasarGuard admins, roles, groups, and users
// directly into Kashinet Panel's active database inside a single transaction.
func (s *ServerService) ImportPasarGuardBackup(file multipart.File, filename string, mode string, migrateSettings bool) (*PasarGuardImportReport, error) {
	if mode == "" {
		mode = "replace"
	}
	if mode != "replace" && mode != "merge" {
		return nil, fmt.Errorf("invalid migration mode: %s (expected replace or merge)", mode)
	}

	kind, extractedPath, cleanup, err := extractPasarGuardSource(file, filename)
	if err != nil {
		logger.Errorf("[PasarGuardImport] extract failed: %v", err)
		return nil, err
	}
	defer cleanup()
	logger.Infof("[PasarGuardImport] extracted kind=%s path=%s", kind, extractedPath)

	var ds *pgDataset
	if kind == "pg_dump" {
		ds, err = parsePasarGuardPgDump(extractedPath)
	} else {
		ds, err = parsePasarGuardSQLite(extractedPath)
	}
	if err != nil {
		logger.Errorf("[PasarGuardImport] parse %s failed: %v", kind, err)
		return nil, fmt.Errorf("failed to parse PasarGuard %s: %w", kind, err)
	}
	logger.Infof("[PasarGuardImport] parsed roles=%d admins=%d groups=%d users=%d", len(ds.Roles), len(ds.Admins), len(ds.Groups), len(ds.Users))

	if errStop := s.stopXrayService(XrayOriginDatabaseRestore); errStop != nil {
		logger.Warningf("Failed to stop Xray before PasarGuard import: %v", errStop)
	}

	db := database.GetDB()
	report := &PasarGuardImportReport{
		SourceType: ds.SourceType,
		Mode:       mode,
	}

	logger.Infof("[PasarGuardImport] starting DB transaction (mode=%s)", mode)
	err = db.Transaction(func(tx *gorm.DB) error {
		if mode == "replace" {
			clearTables := []string{
				"client_activity_destinations",
				"client_activity_remote_destinations",
				"client_activity_settings",
				"client_external_links",
				"client_global_traffics",
				"client_inbound_traffics",
				"client_inbounds",
				"client_ip_lease_holders",
				"client_traffics",
				"clients",
				"client_groups",
				"inbound_client_ips",
				"inbound_fallbacks",
				"node_client_ips",
				"node_client_traffics",
				"hosts",
				"inbounds",
				"nodes",
				"users",
			}
			for _, tbl := range clearTables {
				if tx.Migrator().HasTable(tbl) {
					if err := tx.Exec(`DELETE FROM "` + tbl + `"`).Error; err != nil {
						return fmt.Errorf("clear table %s: %w", tbl, err)
					}
				}
			}
		}

		// 1. Roles
		type roleRow struct {
			ID        int    `gorm:"column:id"`
			Slug      string `gorm:"column:slug"`
			OwnerRole bool   `gorm:"column:owner_role"`
		}
		var existingRoles []roleRow
		if err := tx.Table("admin_roles").Select("id, slug, owner_role").Find(&existingRoles).Error; err != nil {
			return err
		}
		roleBySlug := make(map[string]int, len(existingRoles))
		fallbackRoleID := 1
		for _, r := range existingRoles {
			roleBySlug[strings.ToLower(r.Slug)] = r.ID
			if r.OwnerRole || strings.ToLower(r.Slug) == "owner" {
				fallbackRoleID = r.ID
			}
		}
		roleIDMap := make(map[int64]int, len(ds.Roles))
		nowMs := time.Now().UnixMilli()

		for _, r := range ds.Roles {
			srcID := pgInt64(r, "id")
			name := strings.TrimSpace(pgStr(r, "name"))
			if name == "" {
				name = fmt.Sprintf("role-%d", srcID)
			}
			slug := pgSlugifyRole(name)
			if existingID, ok := roleBySlug[slug]; ok {
				roleIDMap[srcID] = existingID
				report.RolesMatched++
				continue
			}
			isOwner := pgBool(r, "is_owner") || slug == "owner"
			createdAt := pgTimeMs(r["created_at"], nowMs)
			row := map[string]any{
				"name":        name,
				"slug":        slug,
				"built_in":    false,
				"owner_role":  isOwner,
				"permissions": pgStr(r, "permissions"),
				"limits":      pgStr(r, "limits"),
				"features":    pgStr(r, "features"),
				"access":      pgStr(r, "access"),
				"created_at":  createdAt,
				"updated_at":  createdAt,
			}
			if err := tx.Table("admin_roles").Create(row).Error; err != nil {
				return fmt.Errorf("insert role %s: %w", name, err)
			}
			var created roleRow
			if err := tx.Table("admin_roles").Select("id, slug, owner_role").Where("slug = ?", slug).First(&created).Error; err == nil {
				roleIDMap[srcID] = created.ID
				roleBySlug[slug] = created.ID
			}
			report.RolesInserted++
		}

		// 2. Admins (public.admins -> users)
		type adminRow struct {
			ID       int    `gorm:"column:id"`
			Username string `gorm:"column:username"`
		}
		var existingAdmins []adminRow
		_ = tx.Table("users").Select("id, username").Find(&existingAdmins).Error
		adminByName := make(map[string]int, len(existingAdmins))
		fallbackAdminID := 1
		for i, a := range existingAdmins {
			adminByName[a.Username] = a.ID
			if i == 0 {
				fallbackAdminID = a.ID
			}
		}
		adminIDMap := make(map[int64]int, len(ds.Admins))

		for _, a := range ds.Admins {
			srcID := pgInt64(a, "id")
			username := strings.TrimSpace(pgStr(a, "username"))
			if username == "" {
				continue
			}
			if existingID, ok := adminByName[username]; ok {
				adminIDMap[srcID] = existingID
				report.AdminsSkipped++
				continue
			}
			roleID := roleIDMap[pgInt64(a, "role_id")]
			if roleID == 0 {
				roleID = fallbackRoleID
			}
			status := strings.ToLower(strings.TrimSpace(pgStr(a, "status")))
			if status != "disabled" {
				status = "active"
			}
			createdAt := pgTimeMs(a["created_at"], nowMs)
			updatedAt := pgTimeMs(a["last_status_change"], createdAt)
			row := map[string]any{
				"username":                   username,
				"password":                   pgStr(a, "hashed_password"),
				"login_epoch":                0,
				"role_id":                    roleID,
				"status":                     status,
				"data_limit":                 pgInt64(a, "data_limit"),
				"used_bytes":                 pgInt64(a, "used_traffic"),
				"telegram_id":                pgStr(a, "telegram_id"),
				"discord_webhook":            pgStr(a, "discord_webhook"),
				"support_url":                pgStr(a, "support_url"),
				"profile_title":              pgStr(a, "profile_title"),
				"subscription_domain":        pgStr(a, "sub_domain"),
				"subscription_template_path": pgStr(a, "sub_template"),
				"note":                       pgStr(a, "note"),
				"notification_filters":       pgStr(a, "notification_enable"),
				"permission_overrides":       pgStr(a, "permission_overrides"),
				"created_at":                 createdAt,
				"updated_at":                 updatedAt,
			}
			if err := tx.Table("users").Create(row).Error; err != nil {
				return fmt.Errorf("insert admin %s: %w", username, err)
			}
			var created adminRow
			if err := tx.Table("users").Select("id, username").Where("username = ?", username).First(&created).Error; err == nil {
				adminIDMap[srcID] = created.ID
				adminByName[username] = created.ID
				if report.AdminsInserted == 0 && mode == "replace" {
					fallbackAdminID = created.ID
				}
			}
			report.AdminsInserted++
		}

		// 3. Groups
		groupNameByID := make(map[int64]string, len(ds.Groups))
		if tx.Migrator().HasTable("client_groups") {
			var existingGroups []struct {
				Name string `gorm:"column:name"`
			}
			_ = tx.Table("client_groups").Select("name").Find(&existingGroups).Error
			groupSet := make(map[string]bool, len(existingGroups))
			for _, g := range existingGroups {
				groupSet[g.Name] = true
			}
			for _, g := range ds.Groups {
				gName := strings.TrimSpace(pgStr(g, "name"))
				if gName == "" {
					continue
				}
				groupNameByID[pgInt64(g, "id")] = gName
				if groupSet[gName] {
					continue
				}
				if err := tx.Table("client_groups").Create(map[string]any{
					"name":       gName,
					"reset_up":   0,
					"reset_down": 0,
					"created_at": nowMs,
					"updated_at": nowMs,
				}).Error; err == nil {
					groupSet[gName] = true
					report.GroupsInserted++
				}
			}
		}

		userGroupMap := make(map[int64]string, len(ds.UserGroups))
		for _, ug := range ds.UserGroups {
			uid := pgInt64(ug, "user_id")
			gid := pgInt64(ug, "groups_id")
			if gid == 0 {
				gid = pgInt64(ug, "group_id")
			}
			if _, exists := userGroupMap[uid]; !exists {
				if name, ok := groupNameByID[gid]; ok {
					userGroupMap[uid] = name
				}
			}
		}

		// 4. Users -> clients + client_traffics
		var existingEmails []string
		_ = tx.Table("clients").Pluck("email", &existingEmails).Error
		emailSet := make(map[string]bool, len(existingEmails))
		for _, e := range existingEmails {
			emailSet[e] = true
		}

		resetDaysMap := map[string]int{
			"no_reset": 0,
			"day":      1,
			"week":     7,
			"month":    30,
			"year":     365,
		}

		for _, u := range ds.Users {
			email := strings.TrimSpace(pgStr(u, "username"))
			if email == "" {
				continue
			}
			if emailSet[email] {
				report.UsersSkipped++
				continue
			}

			var ps map[string]map[string]any
			_ = json.Unmarshal([]byte(pgStr(u, "proxy_settings")), &ps)

			getPS := func(proto, field string) string {
				if m, ok := ps[proto]; ok {
					if v, ok2 := m[field]; ok2 && v != nil {
						return fmt.Sprint(v)
					}
				}
				return ""
			}

			uuidVal := getPS("vless", "id")
			if uuidVal == "" {
				uuidVal = getPS("vmess", "id")
			}
			if uuidVal == "" {
				uuidVal = deterministicPGUUID("kashinet-uuid:" + email)
			}
			password := getPS("trojan", "password")
			if password == "" {
				password = getPS("shadowsocks", "password")
			}
			if password == "" {
				password = deterministicPGAlnum("kashinet-pw:"+email, 16)
			}
			auth := getPS("hysteria", "auth")
			if auth == "" {
				auth = deterministicPGAlnum("kashinet-auth:"+email, 16)
			}
			flow := getPS("vless", "flow")
			security := getPS("shadowsocks", "method")
			if security == "" {
				security = "auto"
			}

			status := strings.ToLower(strings.TrimSpace(pgStr(u, "status")))
			enable := status == "active" || status == "on_hold"
			expiryMs := computePasarGuardExpiryMs(u)
			if status == "on_hold" && expiryMs < 0 {
				report.OnHoldCount++
			}
			totalBytes := pgInt64(u, "data_limit")
			usedBytes := pgInt64(u, "used_traffic")
			resetDays := resetDaysMap[strings.ToLower(strings.TrimSpace(pgStr(u, "data_limit_reset_strategy")))]
			createdAt := pgTimeMs(u["created_at"], nowMs)
			updatedAt := pgTimeMs(u["edit_at"], createdAt)
			lastOnline := pgTimeMs(u["online_at"], 0)
			ownerID := adminIDMap[pgInt64(u, "admin_id")]
			if ownerID == 0 {
				ownerID = fallbackAdminID
			}
			srcUID := pgInt64(u, "id")
			subID := deterministicPGAlnum("kashinet-sub:"+email+":"+uuidVal, 16)
			clientGUID := deterministicPGUUID("kashinet-guid:" + email + ":" + uuidVal)

			clientRow := map[string]any{
				"email":                      email,
				"client_guid":                clientGUID,
				"sub_id":                     subID,
				"uuid":                       uuidVal,
				"password":                   password,
				"auth":                       auth,
				"flow":                       flow,
				"security":                   security,
				"reverse":                    "",
				"wg_private_key":             getPS("wireguard", "private_key"),
				"wg_public_key":              getPS("wireguard", "public_key"),
				"wg_allowed_ips":             "",
				"wg_pre_shared_key":          "",
				"wg_keep_alive":              0,
				"secret":                     "",
				"ad_tag":                     "",
				"limit_ip":                   pgInt64(u, "hwid_limit"),
				"upload_mbps":                0,
				"download_mbps":              0,
				"total_gb":                   totalBytes,
				"expiry_time":                expiryMs,
				"enable":                     enable,
				"tg_id":                      0,
				"group_name":                 userGroupMap[srcUID],
				"comment":                    pgStr(u, "note"),
				"reset":                      resetDays,
				"owner_admin_id":             ownerID,
				"disabled_by_owner_admin_id": 0,
				"created_by_admin_id":        ownerID,
				"created_at":                 createdAt,
				"updated_at":                 updatedAt,
			}
			if err := tx.Table("clients").Create(clientRow).Error; err != nil {
				return fmt.Errorf("insert client %s: %w", email, err)
			}
			if tx.Migrator().HasTable("client_traffics") {
				trafficRow := map[string]any{
					"inbound_id":  0,
					"enable":      enable,
					"email":       email,
					"up":          0,
					"down":        usedBytes,
					"expiry_time": expiryMs,
					"total":       totalBytes,
					"reset":       resetDays,
					"last_online": lastOnline,
				}
				if err := tx.Table("client_traffics").Create(trafficRow).Error; err != nil {
					return fmt.Errorf("insert client_traffics %s: %w", email, err)
				}
			}
			emailSet[email] = true
			report.UsersInserted++
		}

		// 5. Optional subscription settings
		if migrateSettings && len(ds.Settings) > 0 && tx.Migrator().HasTable("settings") {
			var sub map[string]any
			_ = json.Unmarshal([]byte(pgStr(ds.Settings[0], "subscription")), &sub)
			pairs := []struct {
				k string
				v any
			}{
				{"subSupportUrl", sub["support_url"]},
				{"subTitle", sub["profile_title"]},
				{"subAnnounce", sub["announce"]},
				{"subUpdates", sub["update_interval"]},
			}
			for _, p := range pairs {
				if p.v == nil || fmt.Sprint(p.v) == "" {
					continue
				}
				val := fmt.Sprint(p.v)
				var cnt int64
				tx.Table("settings").Where("key = ?", p.k).Count(&cnt)
				if cnt > 0 {
					tx.Table("settings").Where("key = ?", p.k).Update("value", val)
				} else {
					tx.Table("settings").Create(map[string]any{"key": p.k, "value": val})
				}
				report.SettingsMigrated++
			}
		}

		return nil
	})
	if err != nil {
		return nil, err
	}
	return report, nil
}
