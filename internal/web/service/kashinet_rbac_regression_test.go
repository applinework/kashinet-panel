package service

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestKashiNetResellerInboundsAndToggle(t *testing.T) {
	setupBulkDB(t)
	db := database.GetDB()
	svc := &ClientService{}
	inboundSvc := &InboundService{}

	ownerRole := &model.AdminRole{
		Name:            "Test Owner RBAC",
		Slug:            "test-owner-rbac",
		OwnerRole:       true,
		PermissionsJSON: `{}`,
		LimitsJSON:      `{}`,
		FeaturesJSON:    `{}`,
		AccessJSON:      `{"allow_all_inbounds":true,"allow_all_groups":true}`,
	}
	if err := db.Create(ownerRole).Error; err != nil {
		t.Fatalf("create owner role: %v", err)
	}

	owner := &model.User{
		Username: "owner_rbac",
		Password: "secret",
		RoleId:   ownerRole.Id,
		Status:   model.AdminStatusActive,
	}
	if err := db.Create(owner).Error; err != nil {
		t.Fatalf("create owner user: %v", err)
	}

	ib1 := &model.Inbound{
		UserId:   owner.Id,
		Tag:      "vless-reseller-1",
		Enable:   true,
		Port:     24001,
		Protocol: model.VLESS,
		Settings: `{"clients":[]}`,
	}
	ib2 := &model.Inbound{
		UserId:   owner.Id,
		Tag:      "vless-reseller-2",
		Enable:   true,
		Port:     24002,
		Protocol: model.VLESS,
		Settings: `{"clients":[]}`,
	}
	if err := db.Create(ib1).Error; err != nil {
		t.Fatalf("create ib1: %v", err)
	}
	if err := db.Create(ib2).Error; err != nil {
		t.Fatalf("create ib2: %v", err)
	}

	resellerRole := &model.AdminRole{
		Name:            "Test Reseller RBAC",
		Slug:            "test-reseller-rbac",
		OwnerRole:       false,
		PermissionsJSON: `{"users":{"view":"own","create":true,"update":"own","delete":"own"},"inbounds":{"view":true}}`,
		LimitsJSON:      `{}`,
		FeaturesJSON:    `{}`,
		AccessJSON:      fmt.Sprintf(`{"allowed_inbound_ids":[%d],"allow_all_groups":true}`, ib1.Id),
	}
	if err := db.Create(resellerRole).Error; err != nil {
		t.Fatalf("create reseller role: %v", err)
	}

	reseller := &model.User{
		Username: "reseller_rbac",
		Password: "secret",
		RoleId:   resellerRole.Id,
		Status:   model.AdminStatusActive,
	}
	if err := db.Create(reseller).Error; err != nil {
		t.Fatalf("create reseller user: %v", err)
	}

	ownerEmail := "owner-cfg@example.com"
	resellerEmail := "reseller-cfg@example.com"

	if _, err := svc.CreateForAdmin(inboundSvc, &ClientCreatePayload{
		Client: model.Client{
			Email:  ownerEmail,
			ID:     "11111111-1111-4111-8111-111111111111",
			SubID:  "sub-owner-rbac",
			Enable: true,
		},
		InboundIds: []int{ib1.Id},
	}, owner); err != nil {
		t.Fatalf("create owner client: %v", err)
	}

	if _, err := svc.CreateForAdmin(inboundSvc, &ClientCreatePayload{
		Client: model.Client{
			Email:  resellerEmail,
			ID:     "22222222-2222-4222-8222-222222222222",
			SubID:  "sub-reseller-rbac",
			Enable: true,
		},
		InboundIds: []int{ib1.Id},
	}, reseller); err != nil {
		t.Fatalf("create reseller client: %v", err)
	}

	// 1. Verify shared inbound queries return owner-owned inbounds for reseller.
	inbounds, err := inboundSvc.GetInbounds(reseller.Id)
	if err != nil {
		t.Fatalf("GetInbounds(reseller): %v", err)
	}
	if len(inbounds) < 2 {
		t.Fatalf("expected GetInbounds(reseller) to return >=2 shared inbounds, got %d", len(inbounds))
	}

	options, err := inboundSvc.GetInboundOptions(reseller.Id)
	if err != nil {
		t.Fatalf("GetInboundOptions(reseller): %v", err)
	}
	if len(options) < 2 {
		t.Fatalf("expected GetInboundOptions(reseller) to return >=2 shared inbound options, got %d", len(options))
	}

	// 2. Verify FilterInboundsClientsForAdmin narrows to allowed inbound (ib1) and own client only.
	filtered := svc.FilterInboundsClientsForAdmin(reseller, inbounds)
	if len(filtered) != 1 || filtered[0].Id != ib1.Id {
		t.Fatalf("expected only inbound %d for reseller, got %d inbounds", ib1.Id, len(filtered))
	}
	var settings map[string]any
	if err := json.Unmarshal([]byte(filtered[0].Settings), &settings); err != nil {
		t.Fatalf("unmarshal filtered inbound settings: %v", err)
	}
	rawClients, _ := settings["clients"].([]any)
	if len(rawClients) != 1 {
		t.Fatalf("expected 1 client in filtered inbound settings, got %d", len(rawClients))
	}
	clientObj, _ := rawClients[0].(map[string]any)
	if clientObj["email"] != resellerEmail {
		t.Fatalf("expected only %q in filtered inbound settings, got %v", resellerEmail, clientObj["email"])
	}
	if len(filtered[0].ClientStats) != 1 || filtered[0].ClientStats[0].Email != resellerEmail {
		t.Fatalf("expected only %q in filtered ClientStats, got %+v", resellerEmail, filtered[0].ClientStats)
	}

	// 3. Verify update/edit/view/read permission aliases all resolve to ClientAccessOwn.
	for _, perm := range []string{"update", "edit", "view", "read"} {
		scope := svc.ClientAccessScopeForAdmin(reseller, perm)
		if scope.Mode != ClientAccessOwn {
			t.Fatalf("expected ClientAccessScopeForAdmin(reseller, %q).Mode == %q, got %q", perm, ClientAccessOwn, scope.Mode)
		}
	}

	updateScope := svc.ClientAccessScopeForAdmin(reseller, "update")

	// 4. Disable -> RequireClientForScopeByEmail -> Re-enable without record not found.
	if _, err := svc.RequireClientForScopeByEmail(updateScope, resellerEmail); err != nil {
		t.Fatalf("RequireClientForScopeByEmail before disable: %v", err)
	}
	if _, err := svc.UpdateByEmailJSON(inboundSvc, resellerEmail, []byte(`{"enable":false}`)); err != nil {
		t.Fatalf("disable reseller client: %v", err)
	}
	recAfterDisable, err := svc.RequireClientForScopeByEmail(updateScope, resellerEmail)
	if err != nil {
		t.Fatalf("RequireClientForScopeByEmail after disable: %v", err)
	}
	if recAfterDisable.Enable {
		t.Fatalf("expected client to be disabled")
	}
	if recAfterDisable.OwnerAdminId != reseller.Id {
		t.Fatalf("expected owner_admin_id %d preserved after disable, got %d", reseller.Id, recAfterDisable.OwnerAdminId)
	}

	if _, err := svc.UpdateByEmailJSON(inboundSvc, resellerEmail, []byte(`{"enable":true}`)); err != nil {
		t.Fatalf("re-enable reseller client: %v", err)
	}
	recAfterEnable, err := svc.RequireClientForScopeByEmail(updateScope, resellerEmail)
	if err != nil {
		t.Fatalf("RequireClientForScopeByEmail after re-enable: %v", err)
	}
	if !recAfterEnable.Enable {
		t.Fatalf("expected client to be re-enabled")
	}
	if recAfterEnable.OwnerAdminId != reseller.Id {
		t.Fatalf("expected owner_admin_id %d preserved after re-enable, got %d", reseller.Id, recAfterEnable.OwnerAdminId)
	}
}
