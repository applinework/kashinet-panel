package service

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestExportAdminDBIsolatesResellerData(t *testing.T) {
	setupBulkDB(t)
	db := database.GetDB()

	var ownerRole model.AdminRole
	if err := db.Where("slug = ?", model.AdminRoleSlugOwner).First(&ownerRole).Error; err != nil {
		t.Fatalf("find owner role: %v", err)
	}
	resellerRole := &model.AdminRole{
		Name:            "Reseller Backup Role",
		Slug:            "reseller-backup-role",
		PermissionsJSON: `{}`,
		LimitsJSON:      `{}`,
		FeaturesJSON:    `{}`,
		AccessJSON:      `{"allowed_inbound_ids": null}`,
	}
	if err := db.Create(resellerRole).Error; err != nil {
		t.Fatalf("create reseller role: %v", err)
	}

	resellerA := &model.User{Username: "reseller_a", Password: "pwA", RoleId: resellerRole.Id, Status: "active"}
	resellerB := &model.User{Username: "reseller_b", Password: "pwB", RoleId: resellerRole.Id, Status: "active"}
	resellerEmpty := &model.User{Username: "reseller_empty", Password: "pwE", RoleId: resellerRole.Id, Status: "active"}
	if err := db.Create(resellerA).Error; err != nil {
		t.Fatalf("create resellerA: %v", err)
	}
	if err := db.Create(resellerB).Error; err != nil {
		t.Fatalf("create resellerB: %v", err)
	}
	if err := db.Create(resellerEmpty).Error; err != nil {
		t.Fatalf("create resellerEmpty: %v", err)
	}

	sharedIn := &model.Inbound{
		Tag:            "shared-vless",
		Port:           4430,
		Protocol:       model.VLESS,
		Enable:         true,
		Up:             500,
		Down:           1500,
		Settings:       `{"clients":[{"id":"aaaa-1111","email":"alice@test"},{"id":"bbbb-2222","email":"bob@test"}],"decryption":"none"}`,
		StreamSettings: `{"network":"tcp","security":"none"}`,
	}
	otherIn := &model.Inbound{
		Tag:            "b-only-vless",
		Port:           4431,
		Protocol:       model.VLESS,
		Enable:         true,
		Settings:       `{"clients":[{"id":"bbbb-2222","email":"bob@test"}],"decryption":"none"}`,
		StreamSettings: `{"network":"tcp","security":"none"}`,
	}
	if err := db.Create(sharedIn).Error; err != nil {
		t.Fatalf("create sharedIn: %v", err)
	}
	if err := db.Create(otherIn).Error; err != nil {
		t.Fatalf("create otherIn: %v", err)
	}

	clientA := &model.ClientRecord{
		Email:        "alice@test",
		SubID:        "sub-alice",
		UUID:         "aaaa-1111",
		Enable:       true,
		OwnerAdminId: resellerA.Id,
	}
	clientB := &model.ClientRecord{
		Email:        "bob@test",
		SubID:        "sub-bob",
		UUID:         "bbbb-2222",
		Enable:       true,
		OwnerAdminId: resellerB.Id,
	}
	if err := db.Create(clientA).Error; err != nil {
		t.Fatalf("create clientA: %v", err)
	}
	if err := db.Create(clientB).Error; err != nil {
		t.Fatalf("create clientB: %v", err)
	}

	_ = db.Create(&model.ClientInbound{ClientId: clientA.Id, InboundId: sharedIn.Id}).Error
	_ = db.Create(&model.ClientInbound{ClientId: clientB.Id, InboundId: sharedIn.Id}).Error
	_ = db.Create(&model.ClientInbound{ClientId: clientB.Id, InboundId: otherIn.Id}).Error
	_ = db.Create(&xray.ClientTraffic{InboundId: sharedIn.Id, Email: "alice@test", Up: 100, Down: 200}).Error
	_ = db.Create(&xray.ClientTraffic{InboundId: sharedIn.Id, Email: "bob@test", Up: 400, Down: 1300}).Error
	_ = db.Create(&model.Setting{Key: "tgBotToken", Value: "SECRET_BOT_TOKEN_123"}).Error
	_ = db.Create(&model.ApiToken{Name: "tok-a", Token: "hash-a"}).Error

	svc := &ServerService{}
	data, filename, err := svc.ExportAdminDB(resellerA.Id)
	if err != nil {
		t.Fatalf("ExportAdminDB failed: %v", err)
	}
	if !strings.HasPrefix(filename, "kashinet-backup-reseller_a_") || !strings.HasSuffix(filename, ".db") {
		t.Fatalf("unexpected filename: %s", filename)
	}
	if bytes.Contains(data, []byte("bob@test")) || bytes.Contains(data, []byte("bbbb-2222")) {
		t.Fatalf("exported raw DB bytes leaked reseller B client data")
	}
	if bytes.Contains(data, []byte("SECRET_BOT_TOKEN_123")) {
		t.Fatalf("exported raw DB bytes leaked sensitive tgBotToken")
	}

	outPath := filepath.Join(t.TempDir(), "exported.db")
	if err := os.WriteFile(outPath, data, 0o600); err != nil {
		t.Fatalf("write exported db: %v", err)
	}
	exDB, err := gorm.Open(sqlite.Open(outPath), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open exported db: %v", err)
	}
	sqlDB, _ := exDB.DB()
	defer sqlDB.Close()

	var exClients []model.ClientRecord
	if err := exDB.Find(&exClients).Error; err != nil {
		t.Fatalf("query clients: %v", err)
	}
	if len(exClients) != 1 || exClients[0].Email != "alice@test" {
		t.Fatalf("expected only alice@test, got %+v", exClients)
	}

	var exInbounds []model.Inbound
	if err := exDB.Find(&exInbounds).Error; err != nil {
		t.Fatalf("query inbounds: %v", err)
	}
	if len(exInbounds) != 1 || exInbounds[0].Id != sharedIn.Id {
		t.Fatalf("expected only sharedIn, got %+v", exInbounds)
	}
	if !strings.Contains(exInbounds[0].Settings, "alice@test") || strings.Contains(exInbounds[0].Settings, "bob@test") {
		t.Fatalf("inbound settings not sanitized: %s", exInbounds[0].Settings)
	}
	if exInbounds[0].Up != 100 || exInbounds[0].Down != 200 {
		t.Fatalf("expected recomputed traffic up=100 down=200, got up=%d down=%d", exInbounds[0].Up, exInbounds[0].Down)
	}

	var exUsers []model.User
	if err := exDB.Find(&exUsers).Error; err != nil {
		t.Fatalf("query users: %v", err)
	}
	if len(exUsers) != 1 || exUsers[0].Username != "reseller_a" || exUsers[0].RoleId != ownerRole.Id {
		t.Fatalf("expected only reseller_a promoted to owner, got %+v", exUsers)
	}

	var tokCount int64
	_ = exDB.Table("api_tokens").Count(&tokCount).Error
	if tokCount != 0 {
		t.Fatalf("expected 0 api_tokens, got %d", tokCount)
	}

	// Empty reseller must succeed without SQL NOT IN () syntax errors.
	if _, _, err := svc.ExportAdminDB(resellerEmpty.Id); err != nil {
		t.Fatalf("ExportAdminDB for empty reseller failed: %v", err)
	}
}
