package service

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestKashiNetBulkTransferOwner(t *testing.T) {
	setupResellerTestDB(t)
	db := database.GetDB()

	reseller := model.User{Username: "reseller1", Password: "pw", Status: "active"}
	if err := db.Create(&reseller).Error; err != nil {
		t.Fatalf("create reseller: %v", err)
	}
	client := model.ClientRecord{Email: "u1@test", OwnerAdminId: 0}
	if err := db.Create(&client).Error; err != nil {
		t.Fatalf("create client: %v", err)
	}

	moved, err := (&ClientService{}).BulkTransferOwner([]string{"u1@test"}, reseller.Id)
	if err != nil {
		t.Fatalf("bulk transfer failed: %v", err)
	}
	if moved != 1 {
		t.Fatalf("expected 1 moved client, got %d", moved)
	}
	var updated model.ClientRecord
	_ = db.Where("email = ?", "u1@test").First(&updated).Error
	if updated.OwnerAdminId != reseller.Id {
		t.Fatalf("expected owner_admin_id=%d, got %d", reseller.Id, updated.OwnerAdminId)
	}
}

func TestKashiNetAuditLogBotGate(t *testing.T) {
	setupResellerTestDB(t)
	svc := &AuditLogService{}
	user := &model.User{Id: 1, Username: "owner"}

	// Without Telegram bot configured, audit log must stay inactive.
	if svc.IsEnabled() {
		t.Fatalf("expected audit log disabled without bot config")
	}
	svc.Record(user, "client.create", "u1@test", "test")
	logs, err := svc.ListRecent(10)
	if err != nil {
		t.Fatalf("list recent: %v", err)
	}
	if len(logs) != 0 {
		t.Fatalf("expected 0 audit logs while disabled, got %d", len(logs))
	}
}
