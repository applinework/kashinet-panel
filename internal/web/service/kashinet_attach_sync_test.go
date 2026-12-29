package service

import (
	"context"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestKashiNetBulkAttachAndAdminSyncEmptySubID(t *testing.T) {
	setupBulkDB(t)
	db := database.GetDB()

	ownerRole := &model.AdminRole{
		Name:            "Attach Owner Role",
		Slug:            "attach-owner-role",
		OwnerRole:       true,
		PermissionsJSON: `{}`,
		LimitsJSON:      `{}`,
		FeaturesJSON:    `{}`,
		AccessJSON:      `{}`,
	}
	if err := db.Create(ownerRole).Error; err != nil {
		t.Fatalf("create role: %v", err)
	}
	owner := &model.User{Username: "owner1", Password: "pw", RoleId: ownerRole.Id, Status: "active"}
	if err := db.Create(owner).Error; err != nil {
		t.Fatalf("create owner: %v", err)
	}

	in1 := &model.Inbound{
		Tag:            "n7-in-2054-tcp",
		Port:           2054,
		Protocol:       model.VLESS,
		Enable:         true,
		Settings:       `{"clients":[],"decryption":"none","fallbacks":[]}`,
		StreamSettings: `{"network":"tcp","security":"none"}`,
	}
	in2 := &model.Inbound{
		Tag:            "in-2",
		Port:           2055,
		Protocol:       model.VLESS,
		Enable:         true,
		Settings:       `{"clients":[],"decryption":"none","fallbacks":[]}`,
		StreamSettings: `{"network":"tcp","security":"none"}`,
	}
	if err := db.Create(in1).Error; err != nil {
		t.Fatalf("create in1: %v", err)
	}
	if err := db.Create(in2).Error; err != nil {
		t.Fatalf("create in2: %v", err)
	}

	cLegacy := &model.ClientRecord{
		Email:        "legacy@test",
		SubID:        "", // empty legacy sub_id!
		UUID:         "11111111-1111-1111-1111-111111111111",
		Enable:       true,
		OwnerAdminId: 0, // owner legacy client
	}
	cNormal := &model.ClientRecord{
		Email:        "normal@test",
		SubID:        "abc1234567890123",
		UUID:         "22222222-2222-2222-2222-222222222222",
		Enable:       true,
		OwnerAdminId: owner.Id,
	}
	if err := db.Create(cLegacy).Error; err != nil {
		t.Fatalf("create cLegacy: %v", err)
	}
	if err := db.Create(cNormal).Error; err != nil {
		t.Fatalf("create cNormal: %v", err)
	}

	clientSvc := &ClientService{}
	inboundSvc := &InboundService{}

	// 1. BulkAttachSelection (Attach existing clients to "n7-in-2054-tcp")
	res, _, err := clientSvc.BulkAttachSelection(context.Background(), inboundSvc, []int{in1.Id}, AttachSelection{
		Mode:      "explicit",
		ClientIDs: []int{cLegacy.Id, cNormal.Id},
	})
	if err != nil {
		t.Fatalf("BulkAttachSelection failed: %v", err)
	}
	if res.Attached != 2 || res.Errors != 0 {
		t.Fatalf("expected attached=2 errors=0, got %+v", res)
	}

	updatedIn1, err := inboundSvc.GetInbound(in1.Id)
	if err != nil {
		t.Fatalf("get in1: %v", err)
	}
	if !strings.Contains(updatedIn1.Settings, "legacy@test") || !strings.Contains(updatedIn1.Settings, "normal@test") {
		t.Fatalf("expected both clients in n7-in-2054-tcp settings, got: %s", updatedIn1.Settings)
	}

	// 2. SyncInboundsForAdmin as Owner must include legacy owner_admin_id=0 client!
	cnt, _, err := clientSvc.SyncInboundsForAdmin(inboundSvc, owner.Id, []int{in2.Id}, "attach")
	if err != nil {
		t.Fatalf("SyncInboundsForAdmin failed: %v", err)
	}
	if cnt != 2 {
		t.Fatalf("expected 2 synced clients for owner (including owner_admin_id=0), got %d", cnt)
	}
}
