package model

// AdminWalletTransaction stores the immutable ledger of reseller wallet changes.
type AdminWalletTransaction struct {
	Id           int     `json:"id" gorm:"primaryKey;autoIncrement"`
	AdminId      int     `json:"adminId" gorm:"column:admin_id;index;not null"`
	ActorAdminId int     `json:"actorAdminId" gorm:"column:actor_admin_id;default:0"`
	Type         string  `json:"type" gorm:"column:type;not null"` // topup, deduct_create, deduct_renew, refund, adjust
	Amount       float64 `json:"amount" gorm:"column:amount;not null"`
	BalanceAfter float64 `json:"balanceAfter" gorm:"column:balance_after;not null"`
	ClientEmail  string  `json:"clientEmail" gorm:"column:client_email"`
	Note         string  `json:"note" gorm:"column:note"`
	CreatedAt    int64   `json:"createdAt" gorm:"autoCreateTime:milli;index"`
}

func (AdminWalletTransaction) TableName() string { return "admin_wallet_transactions" }

// AdminAuditLog records reseller actions ONLY when a Telegram bot is configured.
type AdminAuditLog struct {
	Id            int    `json:"id" gorm:"primaryKey;autoIncrement"`
	AdminId       int    `json:"adminId" gorm:"column:admin_id;index;default:0"`
	AdminUsername string `json:"adminUsername" gorm:"column:admin_username"`
	Action        string `json:"action" gorm:"column:action;index;not null"`
	Target        string `json:"target" gorm:"column:target"`
	Details       string `json:"details" gorm:"column:details;type:text"`
	SentAt        int64  `json:"sentAt" gorm:"column:sent_at;index;default:0"`
	CreatedAt     int64  `json:"createdAt" gorm:"autoCreateTime:milli;index"`
}

func (AdminAuditLog) TableName() string { return "admin_audit_logs" }
