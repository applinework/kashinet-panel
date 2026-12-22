package service

import (
	"database/sql"
	"os"
	"testing"

	_ "github.com/mattn/go-sqlite3"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestKashiNetAutoBackupDualSnapshots(t *testing.T) {
	setupBulkDB(t)
	db := database.GetDB()
	svc := &AutoBackupService{}

	ownerRole := &model.AdminRole{
		Name:            "Backup Owner Role",
		Slug:            "backup-owner-role",
		OwnerRole:       true,
		PermissionsJSON: `{}`,
		LimitsJSON:      `{}`,
		FeaturesJSON:    `{}`,
		AccessJSON:      `{}`,
	}
	resellerRole := &model.AdminRole{
		Name:            "Backup Reseller Role",
		Slug:            "backup-reseller-role",
		OwnerRole:       false,
		PermissionsJSON: `{"users":{"view":"own","create":true,"update":"own"}}`,
		LimitsJSON:      `{}`,
		FeaturesJSON:    `{}`,
		AccessJSON:      `{}`,
	}
	if err := db.Create(ownerRole).Error; err != nil {
		t.Fatalf("create owner role: %v", err)
	}
	if err := db.Create(resellerRole).Error; err != nil {
		t.Fatalf("create reseller role: %v", err)
	}

	owner := &model.User{Username: "bk_owner", Password: "pw", RoleId: ownerRole.Id, Status: model.AdminStatusActive}
	reseller := &model.User{Username: "bk_reseller", Password: "pw", RoleId: resellerRole.Id, Status: model.AdminStatusActive}
	if err := db.Create(owner).Error; err != nil {
		t.Fatalf("create owner: %v", err)
	}
	if err := db.Create(reseller).Error; err != nil {
		t.Fatalf("create reseller: %v", err)
	}

	ib := &model.Inbound{UserId: owner.Id, Tag: "bk-vless", Enable: true, Port: 25001, Protocol: model.VLESS, Settings: `{"clients":[]}`}
	if err := db.Create(ib).Error; err != nil {
		t.Fatalf("create inbound: %v", err)
	}

	clientSvc := &ClientService{}
	inboundSvc := &InboundService{}
	if _, err := clientSvc.CreateForAdmin(inboundSvc, &ClientCreatePayload{
		Client:     model.Client{Email: "bk-client@example.com", ID: "33333333-3333-4333-8333-333333333333", SubID: "sub-bk", Enable: true},
		InboundIds: []int{ib.Id},
	}, reseller); err != nil {
		t.Fatalf("create client: %v", err)
	}

	subjectID := reseller.Id
	if err := db.Create(&model.ApiToken{
		Name:           "bk-delegated",
		Token:          "hash-bk-delegated",
		Kind:           model.ApiTokenKindDelegated,
		SubjectAdminId: &subjectID,
		Scope:          model.ApiScopeAdmin,
		Enabled:        true,
	}).Error; err != nil {
		t.Fatalf("create delegated token: %v", err)
	}

	fullPath, stdPath, summary, err := svc.BuildDualBackups(t.TempDir())
	if err != nil {
		t.Fatalf("BuildDualBackups: %v", err)
	}
	if summary.AdminsCount < 2 || summary.ClientsCount < 1 || summary.InboundsCount < 1 {
		t.Fatalf("unexpected backup summary: %+v", summary)
	}
	for _, p := range []string{fullPath, stdPath} {
		st, err := os.Stat(p)
		if err != nil || st.Size() == 0 {
			t.Fatalf("expected non-empty backup file %s", p)
		}
	}

	fullDB, err := sql.Open("sqlite3", fullPath)
	if err != nil {
		t.Fatalf("open full backup: %v", err)
	}
	defer fullDB.Close()
	if !sqliteTableExists(fullDB, "admin_roles") {
		t.Fatalf("expected full backup to contain admin_roles table")
	}
	if sqliteCount(fullDB, "users") < 2 {
		t.Fatalf("expected full backup to contain owner and reseller users")
	}

	stdDB, err := sql.Open("sqlite3", stdPath)
	if err != nil {
		t.Fatalf("open standard backup: %v", err)
	}
	defer stdDB.Close()
	if sqliteTableExists(stdDB, "admin_roles") {
		t.Fatalf("expected standard backup to drop admin_roles table")
	}
	if sqliteCount(stdDB, "users") != 1 {
		t.Fatalf("expected standard backup to contain exactly 1 owner user, got %d", sqliteCount(stdDB, "users"))
	}
	if sqliteCount(stdDB, "clients") < 1 || sqliteCount(stdDB, "inbounds") < 1 {
		t.Fatalf("expected standard backup to preserve all clients and inbounds")
	}
	var delegatedCount int64
	_ = stdDB.QueryRow(`SELECT COUNT(*) FROM api_tokens WHERE kind = 'delegated'`).Scan(&delegatedCount)
	if delegatedCount != 0 {
		t.Fatalf("expected standard backup to remove delegated tokens, got %d", delegatedCount)
	}
}
