package database

import (
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestKashiNetUpgradeMigration(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "kashinet_legacy.db")
	rawDB, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open legacy db: %v", err)
	}

	// Simulate an existing production KashiNet Panel schema (SQLite)
	stmts := []string{
		`CREATE TABLE admin_roles (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT UNIQUE NOT NULL,
			slug TEXT UNIQUE NOT NULL,
			built_in BOOLEAN DEFAULT 0,
			owner_role BOOLEAN DEFAULT 0,
			permissions TEXT,
			limits TEXT,
			features TEXT,
			access TEXT,
			created_at INTEGER,
			updated_at INTEGER
		)`,
		`CREATE TABLE users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT UNIQUE NOT NULL,
			password TEXT,
			login_epoch INTEGER DEFAULT 0,
			role_id INTEGER DEFAULT 0,
			status TEXT DEFAULT 'active',
			data_limit INTEGER DEFAULT 0,
			used_bytes INTEGER DEFAULT 0,
			telegram_id TEXT,
			discord_webhook TEXT,
			support_url TEXT,
			profile_title TEXT,
			subscription_domain TEXT,
			subscription_template_path TEXT,
			note TEXT,
			notification_filters TEXT,
			permission_overrides TEXT,
			created_at INTEGER,
			updated_at INTEGER
		)`,
		`CREATE TABLE inbounds (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			user_id INTEGER,
			up INTEGER,
			down INTEGER,
			total INTEGER,
			usage_multiplier REAL DEFAULT 1.0,
			remark TEXT,
			sub_sort_index INTEGER DEFAULT 1,
			enable BOOLEAN,
			expiry_time INTEGER,
			traffic_reset TEXT DEFAULT 'never',
			last_traffic_reset_time INTEGER DEFAULT 0,
			listen TEXT,
			port INTEGER,
			protocol TEXT,
			settings TEXT,
			stream_settings TEXT,
			tag TEXT UNIQUE,
			sniffing TEXT,
			node_id INTEGER,
			share_addr_strategy TEXT DEFAULT 'node',
			share_addr TEXT,
			origin_node_guid TEXT
		)`,
		`CREATE TABLE clients (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			email TEXT UNIQUE NOT NULL,
			sub_id TEXT,
			uuid TEXT,
			password TEXT,
			auth TEXT,
			flow TEXT,
			security TEXT,
			reverse TEXT,
			wg_private_key TEXT,
			wg_public_key TEXT,
			wg_allowed_ips TEXT,
			wg_pre_shared_key TEXT,
			wg_keep_alive INTEGER DEFAULT 0,
			wg_forwarded_ports TEXT,
			secret TEXT,
			ad_tag TEXT DEFAULT '',
			limit_ip INTEGER,
			total_gb INTEGER,
			expiry_time INTEGER,
			enable BOOLEAN DEFAULT 1,
			tg_id INTEGER,
			group_name TEXT DEFAULT '',
			comment TEXT,
			reset INTEGER DEFAULT 0,
			owner_admin_id INTEGER DEFAULT 0,
			disabled_by_owner_admin_id INTEGER DEFAULT 0,
			created_by_admin_id INTEGER DEFAULT 0,
			created_at INTEGER,
			updated_at INTEGER
		)`,
		`CREATE TABLE api_tokens (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT UNIQUE NOT NULL,
			token TEXT NOT NULL,
			kind TEXT NOT NULL DEFAULT 'service',
			subject_admin_id INTEGER,
			created_by_admin_id INTEGER,
			scopes TEXT,
			expires_at INTEGER DEFAULT 0,
			enabled BOOLEAN DEFAULT 1,
			created_at INTEGER
		)`,
		`CREATE TABLE client_activity_settings (id INTEGER PRIMARY KEY AUTOINCREMENT, enabled BOOLEAN DEFAULT 0)`,
		`INSERT INTO admin_roles (id, name, slug, built_in, owner_role, permissions) VALUES (1, 'owner', 'owner', 1, 1, '{}')`,
		`INSERT INTO admin_roles (id, name, slug, built_in, owner_role, permissions) VALUES (2, 'ResellerPro', 'reseller-pro', 0, 0, '{}')`,
		`INSERT INTO users (id, username, password, role_id, status, data_limit, used_bytes) VALUES (1, 'rootadmin', 'hash1', 1, 'active', 0, 0)`,
		`INSERT INTO users (id, username, password, role_id, status, data_limit, used_bytes) VALUES (2, 'reseller1', 'hash2', 2, 'active', 107374182400, 5368709120)`,
		`INSERT INTO inbounds (id, user_id, usage_multiplier, remark, enable, port, protocol, tag) VALUES (1, 1, 1.5, 'VLESS-443', 1, 443, 'vless', 'in-443')`,
		`INSERT INTO clients (id, email, uuid, enable, owner_admin_id) VALUES (1, 'alice@test', 'uuid-1', 1, 2)`,
		`INSERT INTO clients (id, email, uuid, enable, owner_admin_id) VALUES (2, 'legacy@test', 'uuid-2', 1, 0)`,
		`INSERT INTO api_tokens (id, name, token, kind, subject_admin_id, created_by_admin_id, scopes, enabled) VALUES (1, 'reseller1-bot', 'sha256abc', 'delegated', 2, 1, '["clients:read"]', 1)`,
	}
	for _, s := range stmts {
		if err := rawDB.Exec(s).Error; err != nil {
			t.Fatalf("seed legacy db (%s): %v", s[:40], err)
		}
	}
	sqlDB, _ := rawDB.DB()
	_ = sqlDB.Close()

	// Run 3x-ui v3.12.0 + KashiNet InitDB migration
	if err := InitDB(dbPath); err != nil {
		t.Fatalf("InitDB upgrade failed: %v", err)
	}
	t.Cleanup(func() { _ = CloseDB() })

	// 1. Verify admins & quotas preserved
	var reseller model.User
	if err := db.Where("username = ?", "reseller1").First(&reseller).Error; err != nil {
		t.Fatalf("reseller1 missing after upgrade: %v", err)
	}
	if reseller.RoleId != 2 || reseller.DataLimit != 107374182400 || reseller.UsedBytes != 5368709120 {
		t.Fatalf("reseller1 data altered: %+v", reseller)
	}

	// 2. Verify clients preserved & unowned client backfilled to owner (id=1)
	var alice, legacy model.ClientRecord
	if err := db.Where("email = ?", "alice@test").First(&alice).Error; err != nil {
		t.Fatalf("alice missing: %v", err)
	}
	if alice.OwnerAdminId != 2 {
		t.Fatalf("alice owner_admin_id expected 2, got %d", alice.OwnerAdminId)
	}
	if err := db.Where("email = ?", "legacy@test").First(&legacy).Error; err != nil {
		t.Fatalf("legacy missing: %v", err)
	}
	if legacy.OwnerAdminId != 1 {
		t.Fatalf("legacy owner_admin_id expected backfill to 1, got %d", legacy.OwnerAdminId)
	}

	// 3. Verify inbound exists after upgrade
	var ib model.Inbound
	if err := db.Where("id = ?", 1).First(&ib).Error; err != nil {
		t.Fatalf("inbound id=1 missing: %v", err)
	}

	// 4. Verify delegated API token preserved with both Kind & Scope
	var tok model.ApiToken
	if err := db.Where("name = ?", "reseller1-bot").First(&tok).Error; err != nil {
		t.Fatalf("api token missing: %v", err)
	}
	if tok.Kind != model.ApiTokenKindDelegated || tok.Scope != model.ApiScopeAdmin || tok.SubjectAdminId == nil || *tok.SubjectAdminId != 2 {
		t.Fatalf("api token altered: %+v", tok)
	}

	// 5. Verify new 3x-ui v3.12.0 tables exist and legacy table was NOT dropped
	for _, table := range []string{"client_hwids", "client_change_logs", "client_traffic_windows", "sub_balancers", "client_activity_settings"} {
		if !db.Migrator().HasTable(table) {
			t.Fatalf("expected table %q to exist after upgrade", table)
		}
	}
}

func TestUpgradeFrom3130WithMembershipRevisionTriggers(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "xui_3130.db")
	rawDB, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open 3.13.0 db: %v", err)
	}
	stmts := []string{
		`CREATE TABLE users (id INTEGER PRIMARY KEY AUTOINCREMENT, username TEXT UNIQUE NOT NULL, password TEXT)`,
		`CREATE TABLE inbounds (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			user_id INTEGER,
			up INTEGER DEFAULT 0,
			down INTEGER DEFAULT 0,
			total INTEGER DEFAULT 0,
			remark TEXT,
			enable BOOLEAN DEFAULT 1,
			expiry_time INTEGER DEFAULT 0,
			listen TEXT,
			port INTEGER UNIQUE,
			protocol TEXT,
			settings TEXT,
			stream_settings TEXT,
			tag TEXT UNIQUE,
			sniffing TEXT
		)`,
		`CREATE TABLE clients (id INTEGER PRIMARY KEY AUTOINCREMENT, email TEXT UNIQUE NOT NULL, uuid TEXT, enable BOOLEAN DEFAULT 1)`,
		`CREATE TABLE client_inbounds (id INTEGER PRIMARY KEY AUTOINCREMENT, client_id INTEGER, inbound_id INTEGER)`,
		`CREATE TRIGGER membership_revision_client_inbounds_insert AFTER INSERT ON client_inbounds BEGIN UPDATE inbounds SET remark = remark WHERE id = NEW.inbound_id; END`,
		`CREATE TRIGGER membership_revision_client_inbounds_update AFTER UPDATE ON client_inbounds BEGIN UPDATE inbounds SET remark = remark WHERE id = NEW.inbound_id; END`,
		`CREATE TRIGGER membership_revision_client_inbounds_delete AFTER DELETE ON client_inbounds BEGIN UPDATE inbounds SET remark = remark WHERE id = OLD.inbound_id; END`,
		`INSERT INTO users (id, username, password) VALUES (1, 'admin', 'hash')`,
		`INSERT INTO inbounds (id, user_id, remark, port, protocol, tag) VALUES (1, 1, 'vless-443', 443, 'vless', 'in-443')`,
		`INSERT INTO clients (id, email, uuid, enable) VALUES (1, 'u1@test', 'uuid-1', 1)`,
		`INSERT INTO client_inbounds (client_id, inbound_id) VALUES (1, 1)`,
	}
	for _, s := range stmts {
		if err := rawDB.Exec(s).Error; err != nil {
			t.Fatalf("seed 3.13.0 db: %v", err)
		}
	}
	sqlDB, _ := rawDB.DB()
	_ = sqlDB.Close()

	if err := InitDB(dbPath); err != nil {
		t.Fatalf("InitDB upgrade from 3.13.0 with membership_revision triggers failed: %v", err)
	}
	t.Cleanup(func() { _ = CloseDB() })

	var dangling int64
	if err := db.Raw(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND name LIKE 'membership_revision_%'`).Scan(&dangling).Error; err != nil {
		t.Fatalf("query triggers: %v", err)
	}
	if dangling != 0 {
		t.Fatalf("expected 0 dangling membership_revision triggers, got %d", dangling)
	}
	var snapCount int64
	if err := db.Raw(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND name = 'snapshot_revision_inbounds_insert'`).Scan(&snapCount).Error; err != nil {
		t.Fatalf("query snapshot trigger: %v", err)
	}
	if snapCount != 1 {
		t.Fatalf("expected snapshot_revision_inbounds_insert trigger to exist")
	}
	var ib model.Inbound
	if err := db.Where("id = ?", 1).First(&ib).Error; err != nil {
		t.Fatalf("inbound id=1 missing after upgrade: %v", err)
	}
}
