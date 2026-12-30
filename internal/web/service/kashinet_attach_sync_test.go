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

func TestSyncInboundsForAdminUpdatesRoleOnAttach(t *testing.T) {
	setupBulkDB(t)
	db := database.GetDB()

	resellerRole := &model.AdminRole{
		Name:            "Sync Role",
		Slug:            "sync-role",
		PermissionsJSON: `{}`,
		LimitsJSON:      `{}`,
		FeaturesJSON:    `{}`,
		AccessJSON:      `{"allowed_inbound_ids": null}`,
	}
	if err := db.Create(resellerRole).Error; err != nil {
		t.Fatalf("create role: %v", err)
	}
	reseller := &model.User{Username: "reseller_sync", Password: "pw", RoleId: resellerRole.Id, Status: "active"}
	if err := db.Create(reseller).Error; err != nil {
		t.Fatalf("create reseller: %v", err)
	}
	in1 := &model.Inbound{Tag: "sync-in-1", Port: 3001, Protocol: model.VLESS, Enable: true, Settings: `{"clients":[],"decryption":"none"}`, StreamSettings: `{"network":"tcp","security":"none"}`}
	in2 := &model.Inbound{Tag: "sync-in-2", Port: 3002, Protocol: model.VLESS, Enable: true, Settings: `{"clients":[],"decryption":"none"}`, StreamSettings: `{"network":"tcp","security":"none"}`}
	if err := db.Create(in1).Error; err != nil {
		t.Fatalf("create in1: %v", err)
	}
	if err := db.Create(in2).Error; err != nil {
		t.Fatalf("create in2: %v", err)
	}

	clientSvc := &ClientService{}
	inboundSvc := &InboundService{}

	// Even with 0 clients, attach must populate allowed_inbound_ids on the role.
	res, err := clientSvc.SyncInboundsForAdminWithRole(inboundSvc, reseller.Id, []int{in1.Id}, "attach")
	if err != nil {
		t.Fatalf("sync attach in1: %v", err)
	}
	if !res.RoleUpdated || res.RoleName != "Sync Role" {
		t.Fatalf("expected RoleUpdated=true RoleName=Sync Role, got %+v", res)
	}

	c := &model.ClientRecord{Email: "rs@test", SubID: "sub-rs", UUID: "33333333-3333-3333-3333-333333333333", Enable: true, OwnerAdminId: reseller.Id}
	if err := db.Create(c).Error; err != nil {
		t.Fatalf("create client: %v", err)
	}

	// Second attach merges into existing allowed_inbound_ids and applies to clients.
	res2, err := clientSvc.SyncInboundsForAdminWithRole(inboundSvc, reseller.Id, []int{in2.Id}, "attach")
	if err != nil {
		t.Fatalf("sync attach in2: %v", err)
	}
	if !res2.RoleUpdated || res2.Count != 1 {
		t.Fatalf("expected RoleUpdated=true Count=1, got %+v", res2)
	}

	var refreshed model.AdminRole
	if err := db.Where("id = ?", resellerRole.Id).First(&refreshed).Error; err != nil {
		t.Fatalf("reload role: %v", err)
	}
	if !strings.Contains(refreshed.AccessJSON, `"allowed_inbound_ids"`) || !strings.Contains(refreshed.AccessJSON, "1") {
		t.Fatalf("unexpected role access json: %s", refreshed.AccessJSON)
	}

	// Detach must not remove the inbound from the role.
	res3, err := clientSvc.SyncInboundsForAdminWithRole(inboundSvc, reseller.Id, []int{in2.Id}, "detach")
	if err != nil {
		t.Fatalf("sync detach in2: %v", err)
	}
	if res3.RoleUpdated {
		t.Fatalf("expected detach not to update role, got %+v", res3)
	}
	var afterDetach model.AdminRole
	_ = db.Where("id = ?", resellerRole.Id).First(&afterDetach).Error
	if afterDetach.AccessJSON != refreshed.AccessJSON {
		t.Fatalf("expected role access unchanged on detach: before=%s after=%s", refreshed.AccessJSON, afterDetach.AccessJSON)
	}
}
