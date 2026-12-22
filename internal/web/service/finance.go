package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"

	"gorm.io/gorm"
)

type FinanceService struct {
	auditService AuditLogService
}

type ResellerWalletView struct {
	Id              int     `json:"id"`
	Username        string  `json:"username"`
	RoleId          int     `json:"roleId"`
	RoleName        string  `json:"roleName"`
	OwnerRole       bool    `json:"ownerRole"`
	Status          string  `json:"status"`
	DataLimit       int64   `json:"dataLimit"`
	UsedBytes       int64   `json:"usedBytes"`
	WalletEnabled   bool    `json:"walletEnabled"`
	WalletBalance   float64 `json:"walletBalance"`
	Currency        string  `json:"currency"`
	PricePerGB      float64 `json:"pricePerGb"`
	PricePerAccount float64 `json:"pricePerAccount"`
	ExpireAt        int64   `json:"expireAt"`
	ProfileTitle    string  `json:"profileTitle"`
	SupportURL      string  `json:"supportUrl"`
	BrandLogoURL    string  `json:"brandLogoUrl"`
	BrandGuideURL   string  `json:"brandGuideUrl"`
	TelegramID      string  `json:"telegramId"`
}

type RolePricingView struct {
	Id              int     `json:"id"`
	Name            string  `json:"name"`
	Slug            string  `json:"slug"`
	OwnerRole       bool    `json:"ownerRole"`
	PricePerGB      float64 `json:"pricePerGb"`
	PricePerAccount float64 `json:"pricePerAccount"`
	Currency        string  `json:"currency"`
}

type ResellerBillingUpdateRequest struct {
	WalletEnabled bool   `json:"walletEnabled"`
	ExpireAt      int64  `json:"expireAt"`
	Currency      string `json:"currency"`
	ProfileTitle  string `json:"profileTitle"`
	SupportURL    string `json:"supportUrl"`
	BrandLogoURL  string `json:"brandLogoUrl"`
	BrandGuideURL string `json:"brandGuideUrl"`
}

func (s *FinanceService) buildWalletView(u model.User, roleMap map[int]model.AdminRole) ResellerWalletView {
	r := roleMap[u.RoleId]
	cur := strings.TrimSpace(u.Currency)
	if cur == "" {
		cur = strings.TrimSpace(r.Currency)
	}
	if cur == "" {
		cur = "IRT"
	}
	return ResellerWalletView{
		Id:              u.Id,
		Username:        u.Username,
		RoleId:          u.RoleId,
		RoleName:        r.Name,
		OwnerRole:       r.OwnerRole,
		Status:          u.Status,
		DataLimit:       u.DataLimit,
		UsedBytes:       u.UsedBytes,
		WalletEnabled:   u.WalletEnabled,
		WalletBalance:   u.WalletBalance,
		Currency:        cur,
		PricePerGB:      r.PricePerGB,
		PricePerAccount: r.PricePerAccount,
		ExpireAt:        u.ExpireAt,
		ProfileTitle:    u.ProfileTitle,
		SupportURL:      u.SupportURL,
		BrandLogoURL:    u.BrandLogoURL,
		BrandGuideURL:   u.BrandGuideURL,
		TelegramID:      u.TelegramID,
	}
}

func (s *FinanceService) loadRoleMap(db *gorm.DB) map[int]model.AdminRole {
	var roles []model.AdminRole
	_ = db.Find(&roles).Error
	m := make(map[int]model.AdminRole, len(roles))
	for _, r := range roles {
		m[r.Id] = r
	}
	return m
}

func (s *FinanceService) ListResellerWallets() ([]ResellerWalletView, error) {
	db := database.GetDB()
	var users []model.User
	if err := db.Order("id ASC").Find(&users).Error; err != nil {
		return nil, err
	}
	roles := s.loadRoleMap(db)
	out := make([]ResellerWalletView, 0, len(users))
	for _, u := range users {
		out = append(out, s.buildWalletView(u, roles))
	}
	return out, nil
}

func (s *FinanceService) GetMyWallet(user *model.User) (*ResellerWalletView, []model.AdminWalletTransaction, error) {
	if user == nil || user.Id <= 0 {
		return nil, nil, errors.New("not logged in")
	}
	db := database.GetDB()
	var fresh model.User
	if err := db.Where("id = ?", user.Id).First(&fresh).Error; err != nil {
		return nil, nil, err
	}
	roles := s.loadRoleMap(db)
	view := s.buildWalletView(fresh, roles)
	txs, err := s.ListTransactions(fresh.Id, 100)
	return &view, txs, err
}

func (s *FinanceService) ListRolePricing() ([]RolePricingView, error) {
	db := database.GetDB()
	var roles []model.AdminRole
	if err := db.Order("id ASC").Find(&roles).Error; err != nil {
		return nil, err
	}
	out := make([]RolePricingView, 0, len(roles))
	for _, r := range roles {
		cur := strings.TrimSpace(r.Currency)
		if cur == "" {
			cur = "IRT"
		}
		out = append(out, RolePricingView{
			Id:              r.Id,
			Name:            r.Name,
			Slug:            r.Slug,
			OwnerRole:       r.OwnerRole,
			PricePerGB:      r.PricePerGB,
			PricePerAccount: r.PricePerAccount,
			Currency:        cur,
		})
	}
	return out, nil
}

func (s *FinanceService) UpdateRolePricing(roleId int, pricePerGB, pricePerAccount float64, currency string) (*RolePricingView, error) {
	if roleId <= 0 {
		return nil, errors.New("invalid role id")
	}
	if pricePerGB < 0 || pricePerAccount < 0 {
		return nil, errors.New("prices cannot be negative")
	}
	cur := strings.ToUpper(strings.TrimSpace(currency))
	if cur == "" {
		cur = "IRT"
	}
	db := database.GetDB()
	var role model.AdminRole
	if err := db.Where("id = ?", roleId).First(&role).Error; err != nil {
		return nil, err
	}
	if err := db.Model(&model.AdminRole{}).Where("id = ?", roleId).Updates(map[string]any{
		"price_per_gb":      pricePerGB,
		"price_per_account": pricePerAccount,
		"currency":          cur,
	}).Error; err != nil {
		return nil, err
	}
	return &RolePricingView{
		Id:              role.Id,
		Name:            role.Name,
		Slug:            role.Slug,
		OwnerRole:       role.OwnerRole,
		PricePerGB:      pricePerGB,
		PricePerAccount: pricePerAccount,
		Currency:        cur,
	}, nil
}

func (s *FinanceService) UpdateResellerBilling(adminId int, actor *model.User, req ResellerBillingUpdateRequest) (*ResellerWalletView, error) {
	if adminId <= 0 {
		return nil, errors.New("invalid admin id")
	}
	cur := strings.ToUpper(strings.TrimSpace(req.Currency))
	if cur == "" {
		cur = "IRT"
	}
	expireAt := req.ExpireAt
	if expireAt < 0 {
		expireAt = 0
	}
	db := database.GetDB()
	var u model.User
	if err := db.Where("id = ?", adminId).First(&u).Error; err != nil {
		return nil, err
	}
	updates := map[string]any{
		"wallet_enabled":  req.WalletEnabled,
		"expire_at":       expireAt,
		"currency":        cur,
		"profile_title":   strings.TrimSpace(req.ProfileTitle),
		"support_url":     strings.TrimSpace(req.SupportURL),
		"brand_logo_url":  strings.TrimSpace(req.BrandLogoURL),
		"brand_guide_url": strings.TrimSpace(req.BrandGuideURL),
	}
	if err := db.Model(&model.User{}).Where("id = ?", adminId).Updates(updates).Error; err != nil {
		return nil, err
	}
	_ = db.Where("id = ?", adminId).First(&u).Error
	s.auditService.Record(actor, "admin.billing", u.Username, fmt.Sprintf("wallet=%v expireAt=%d", req.WalletEnabled, expireAt))
	view := s.buildWalletView(u, s.loadRoleMap(db))
	return &view, nil
}

func (s *FinanceService) AdjustWallet(adminId int, actor *model.User, amount float64, txType, note string) (*ResellerWalletView, error) {
	if adminId <= 0 {
		return nil, errors.New("invalid admin id")
	}
	if math.IsNaN(amount) || math.IsInf(amount, 0) || amount == 0 {
		return nil, errors.New("amount must be non-zero")
	}
	txType = strings.TrimSpace(txType)
	if txType == "" {
		if amount > 0 {
			txType = "topup"
		} else {
			txType = "adjust"
		}
	}
	actorID := 0
	if actor != nil {
		actorID = actor.Id
	}

	db := database.GetDB()
	var updated model.User
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("id = ?", adminId).First(&updated).Error; err != nil {
			return err
		}
		next := updated.WalletBalance + amount
		if next < 0 {
			return errors.New("insufficient wallet balance")
		}
		if err := tx.Model(&model.User{}).Where("id = ?", adminId).Update("wallet_balance", next).Error; err != nil {
			return err
		}
		updated.WalletBalance = next
		return tx.Create(&model.AdminWalletTransaction{
			AdminId:      adminId,
			ActorAdminId: actorID,
			Type:         txType,
			Amount:       amount,
			BalanceAfter: next,
			Note:         strings.TrimSpace(note),
		}).Error
	})
	if err != nil {
		return nil, err
	}
	s.auditService.Record(actor, "admin.wallet", updated.Username, fmt.Sprintf("type=%s amount=%.2f balance=%.2f note=%s", txType, amount, updated.WalletBalance, note))
	view := s.buildWalletView(updated, s.loadRoleMap(db))
	return &view, nil
}

func (s *FinanceService) ListTransactions(adminId, limit int) ([]model.AdminWalletTransaction, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	db := database.GetDB()
	q := db.Model(&model.AdminWalletTransaction{}).Order("id DESC").Limit(limit)
	if adminId > 0 {
		q = q.Where("admin_id = ?", adminId)
	}
	var rows []model.AdminWalletTransaction
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *FinanceService) charge(user *model.User, totalBytes int64, includeBaseFee bool, txType, email, note string) (float64, error) {
	if user == nil || user.Id <= 0 {
		return 0, nil
	}
	db := database.GetDB()
	if db == nil {
		return 0, nil
	}
	var fresh model.User
	if err := db.Where("id = ?", user.Id).First(&fresh).Error; err != nil {
		return 0, nil
	}
	if !fresh.WalletEnabled {
		return 0, nil
	}
	var role model.AdminRole
	if err := db.Where("id = ?", fresh.RoleId).First(&role).Error; err != nil || role.OwnerRole {
		return 0, nil
	}
	gb := 0.0
	if totalBytes > 0 {
		gb = float64(totalBytes) / (1024.0 * 1024.0 * 1024.0)
	}
	cost := gb * role.PricePerGB
	if includeBaseFee {
		cost += role.PricePerAccount
	}
	cost = math.Round(cost*100) / 100
	if cost <= 0 {
		return 0, nil
	}

	err := db.Transaction(func(tx *gorm.DB) error {
		var u model.User
		if err := tx.Where("id = ?", fresh.Id).First(&u).Error; err != nil {
			return err
		}
		if u.WalletBalance < cost {
			return fmt.Errorf("insufficient wallet balance: required %.2f %s, available %.2f %s", cost, u.Currency, u.WalletBalance, u.Currency)
		}
		next := math.Round((u.WalletBalance-cost)*100) / 100
		if err := tx.Model(&model.User{}).Where("id = ?", u.Id).Update("wallet_balance", next).Error; err != nil {
			return err
		}
		return tx.Create(&model.AdminWalletTransaction{
			AdminId:      u.Id,
			ActorAdminId: u.Id,
			Type:         txType,
			Amount:       -cost,
			BalanceAfter: next,
			ClientEmail:  email,
			Note:         note,
		}).Error
	})
	if err != nil {
		return 0, err
	}
	return cost, nil
}

func (s *FinanceService) ChargeForClientCreate(user *model.User, totalBytes int64, email string) (float64, error) {
	return s.charge(user, totalBytes, true, "deduct_create", email, fmt.Sprintf("Create client %s", email))
}

func (s *FinanceService) ChargeForClientRenew(user *model.User, addedBytes int64, email string) (float64, error) {
	if addedBytes <= 0 {
		return 0, nil
	}
	return s.charge(user, addedBytes, false, "deduct_renew", email, fmt.Sprintf("Renew/add quota for %s", email))
}

func (s *FinanceService) RefundClientCharge(user *model.User, amount float64, email, note string) {
	if user == nil || user.Id <= 0 || amount <= 0 {
		return
	}
	db := database.GetDB()
	if db == nil {
		return
	}
	_ = db.Transaction(func(tx *gorm.DB) error {
		var u model.User
		if err := tx.Where("id = ?", user.Id).First(&u).Error; err != nil {
			return err
		}
		next := math.Round((u.WalletBalance+amount)*100) / 100
		if err := tx.Model(&model.User{}).Where("id = ?", u.Id).Update("wallet_balance", next).Error; err != nil {
			return err
		}
		return tx.Create(&model.AdminWalletTransaction{
			AdminId:      u.Id,
			ActorAdminId: u.Id,
			Type:         "refund",
			Amount:       amount,
			BalanceAfter: next,
			ClientEmail:  email,
			Note:         note,
		}).Error
	})
}

func SendTelegramText(botToken, chatID, text string) error {
	payload, _ := json.Marshal(map[string]any{
		"chat_id": chatID,
		"text":    text,
	})
	url := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", botToken)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("telegram sendMessage returned HTTP %d", resp.StatusCode)
	}
	return nil
}
