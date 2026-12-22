package service

import (
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestKashiNetFinanceWalletExpiryAndTransfer(t *testing.T) {
	setupBulkDB(t)
	db := database.GetDB()
	financeSvc := &FinanceService{}
	clientSvc := &ClientService{}
	inboundSvc := &InboundService{}

	ownerRole := &model.AdminRole{Name: "Fin Owner", Slug: "fin-owner", OwnerRole: true, PermissionsJSON: `{}`, LimitsJSON: `{}`, FeaturesJSON: `{}`, AccessJSON: `{}`}
	resellerRole := &model.AdminRole{
		Name:            "Fin Reseller",
		Slug:            "fin-reseller",
		OwnerRole:       false,
		PermissionsJSON: `{"users":{"view":"own","create":true,"update":"own"}}`,
		LimitsJSON:      `{}`,
		FeaturesJSON:    `{}`,
		AccessJSON:      `{}`,
		PricePerGB:      10,
		PricePerAccount: 5,
		Currency:        "IRT",
	}
	if err := db.Create(ownerRole).Error; err != nil {
		t.Fatalf("create owner role: %v", err)
	}
	if err := db.Create(resellerRole).Error; err != nil {
		t.Fatalf("create reseller role: %v", err)
	}

	owner := &model.User{Username: "fin_owner", Password: "pw", RoleId: ownerRole.Id, Status: model.AdminStatusActive}
	reseller := &model.User{Username: "fin_reseller", Password: "pw", RoleId: resellerRole.Id, Status: model.AdminStatusActive, WalletEnabled: true, WalletBalance: 20, Currency: "IRT"}
	reseller2 := &model.User{Username: "fin_reseller2", Password: "pw", RoleId: resellerRole.Id, Status: model.AdminStatusActive}
	if err := db.Create(owner).Error; err != nil {
		t.Fatalf("create owner: %v", err)
	}
	if err := db.Create(reseller).Error; err != nil {
		t.Fatalf("create reseller: %v", err)
	}
	if err := db.Create(reseller2).Error; err != nil {
		t.Fatalf("create reseller2: %v", err)
	}

	ib := &model.Inbound{UserId: owner.Id, Tag: "fin-vless", Enable: true, Port: 26001, Protocol: model.VLESS, Settings: `{"clients":[]}`}
	if err := db.Create(ib).Error; err != nil {
		t.Fatalf("create inbound: %v", err)
	}

	// 1 GB client costs 5 (base) + 10 (1 GB) = 15 IRT; balance 20 -> 5 remaining.
	oneGB := int64(1024 * 1024 * 1024)
	if _, err := clientSvc.CreateForAdmin(inboundSvc, &ClientCreatePayload{
		Client:     model.Client{Email: "fin-c1@example.com", ID: "44444444-4444-4444-8444-444444444444", SubID: "sub-fin1", Enable: true, TotalGB: oneGB},
		InboundIds: []int{ib.Id},
	}, reseller); err != nil {
		t.Fatalf("create paid client: %v", err)
	}

	var fresh model.User
	_ = db.Where("id = ?", reseller.Id).First(&fresh).Error
	if fresh.WalletBalance != 5 {
		t.Fatalf("expected wallet balance 5, got %.2f", fresh.WalletBalance)
	}

	// Second 1 GB client should fail due to insufficient wallet balance.
	if _, err := clientSvc.CreateForAdmin(inboundSvc, &ClientCreatePayload{
		Client:     model.Client{Email: "fin-c2@example.com", ID: "55555555-5555-4555-8555-555555555555", SubID: "sub-fin2", Enable: true, TotalGB: oneGB},
		InboundIds: []int{ib.Id},
	}, reseller); err == nil {
		t.Fatalf("expected insufficient wallet balance error")
	}

	// Transfer client ownership to reseller2.
	transferred, err := clientSvc.BulkTransferOwner([]string{"fin-c1@example.com"}, reseller2.Id)
	if err != nil || transferred != 1 {
		t.Fatalf("BulkTransferOwner failed: transferred=%d err=%v", transferred, err)
	}
	var rec model.ClientRecord
	_ = db.Where("email = ?", "fin-c1@example.com").First(&rec).Error
	if rec.OwnerAdminId != reseller2.Id {
		t.Fatalf("expected owner %d after transfer, got %d", reseller2.Id, rec.OwnerAdminId)
	}

	// Ledger has 1 deduct_create entry.
	txs, err := financeSvc.ListTransactions(reseller.Id, 20)
	if err != nil || len(txs) != 1 || txs[0].Type != "deduct_create" {
		t.Fatalf("unexpected ledger entries: %+v err=%v", txs, err)
	}

	// Expiry timestamp persists properly.
	future := time.Now().Add(30 * 24 * time.Hour).UnixMilli()
	if _, err := financeSvc.UpdateResellerBilling(reseller.Id, owner, ResellerBillingUpdateRequest{
		WalletEnabled: true,
		ExpireAt:      future,
		Currency:      "IRT",
		ProfileTitle:  "VIP VPN",
	}); err != nil {
		t.Fatalf("UpdateResellerBilling: %v", err)
	}
}

func TestKashiNetAuditLogBotGate(t *testing.T) {
	setupBulkDB(t)
	auditSvc := &AuditLogService{}
	settingSvc := &SettingService{}

	// No bot configured -> Record must be a complete no-op.
	if auditSvc.IsAuditLogActive() {
		t.Fatalf("expected audit log inactive without Telegram bot")
	}
	auditSvc.Record(&model.User{Id: 2, Username: "reseller_x"}, "client.create", "a@b", "test")
	logs, active, err := auditSvc.ListLogs(10)
	if err != nil || active || len(logs) != 0 {
		t.Fatalf("expected 0 logs when inactive, got active=%v len=%d err=%v", active, len(logs), err)
	}

	// Configure bot -> Record now stores audit entries.
	_ = settingSvc.saveSetting(settingAutoBackupBotToken, "123456:ABCDEF")
	_ = settingSvc.saveSetting(settingAutoBackupChatId, "987654321")
	if !auditSvc.IsAuditLogActive() {
		t.Fatalf("expected audit log active once Telegram bot is configured")
	}
	auditSvc.Record(&model.User{Id: 2, Username: "reseller_x"}, "client.delete", "a@b", "deleted")
	logs, active, err = auditSvc.ListLogs(10)
	if err != nil || !active || len(logs) != 1 || logs[0].Action != "client.delete" {
		t.Fatalf("expected 1 logged entry, got active=%v logs=%+v err=%v", active, logs, err)
	}
}
