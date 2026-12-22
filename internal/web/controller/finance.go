package controller

import (
	"strconv"

	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"

	"github.com/gin-gonic/gin"
)

type FinanceController struct {
	financeService service.FinanceService
	auditService   service.AuditLogService
}

func NewFinanceController(g *gin.RouterGroup) *FinanceController {
	a := &FinanceController{}
	a.initRouter(g)
	return a
}

func (a *FinanceController) initRouter(g *gin.RouterGroup) {
	g.GET("/my", a.getMyWallet)

	g.GET("/wallets", requireOwnerAdminMiddleware(), a.listWallets)
	g.POST("/wallets/:id/adjust", requireOwnerAdminMiddleware(), a.adjustWallet)
	g.POST("/wallets/:id/billing", requireOwnerAdminMiddleware(), a.updateBilling)
	g.GET("/roles", requireOwnerAdminMiddleware(), a.listRoles)
	g.POST("/roles/:id/pricing", requireOwnerAdminMiddleware(), a.updateRolePricing)
	g.GET("/transactions", requireOwnerAdminMiddleware(), a.listTransactions)
	g.GET("/auditLogs", requireOwnerAdminMiddleware(), a.listAuditLogs)
	g.POST("/auditLogs/sendNow", requireOwnerAdminMiddleware(), a.sendAuditLogsNow)
}

func (a *FinanceController) getMyWallet(c *gin.Context) {
	user := session.GetLoginUser(c)
	wallet, txs, err := a.financeService.GetMyWallet(user)
	if err != nil {
		jsonMsg(c, err.Error(), err)
		return
	}
	jsonObj(c, gin.H{"wallet": wallet, "transactions": txs}, nil)
}

func (a *FinanceController) listWallets(c *gin.Context) {
	rows, err := a.financeService.ListResellerWallets()
	jsonObj(c, rows, err)
}

func (a *FinanceController) adjustWallet(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, "invalid admin id", err)
		return
	}
	var req struct {
		Amount float64 `json:"amount"`
		Type   string  `json:"type"`
		Note   string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, "invalid request", err)
		return
	}
	view, err := a.financeService.AdjustWallet(id, session.GetLoginUser(c), req.Amount, req.Type, req.Note)
	if err != nil {
		jsonMsg(c, err.Error(), err)
		return
	}
	jsonMsgObj(c, "Wallet updated successfully", view, nil)
}

func (a *FinanceController) updateBilling(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, "invalid admin id", err)
		return
	}
	var req service.ResellerBillingUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, "invalid request", err)
		return
	}
	view, err := a.financeService.UpdateResellerBilling(id, session.GetLoginUser(c), req)
	if err != nil {
		jsonMsg(c, err.Error(), err)
		return
	}
	jsonMsgObj(c, "Billing & branding updated", view, nil)
}

func (a *FinanceController) listRoles(c *gin.Context) {
	rows, err := a.financeService.ListRolePricing()
	jsonObj(c, rows, err)
}

func (a *FinanceController) updateRolePricing(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, "invalid role id", err)
		return
	}
	var req struct {
		PricePerGB      float64 `json:"pricePerGb"`
		PricePerAccount float64 `json:"pricePerAccount"`
		Currency        string  `json:"currency"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, "invalid request", err)
		return
	}
	view, err := a.financeService.UpdateRolePricing(id, req.PricePerGB, req.PricePerAccount, req.Currency)
	if err != nil {
		jsonMsg(c, err.Error(), err)
		return
	}
	jsonMsgObj(c, "Role pricing saved", view, nil)
}

func (a *FinanceController) listTransactions(c *gin.Context) {
	adminID, _ := strconv.Atoi(c.Query("adminId"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	rows, err := a.financeService.ListTransactions(adminID, limit)
	jsonObj(c, rows, err)
}

func (a *FinanceController) listAuditLogs(c *gin.Context) {
	limit, _ := strconv.Atoi(c.Query("limit"))
	rows, active, err := a.auditService.ListLogs(limit)
	if err != nil {
		jsonMsg(c, err.Error(), err)
		return
	}
	jsonObj(c, gin.H{"active": active, "logs": rows}, nil)
}

func (a *FinanceController) sendAuditLogsNow(c *gin.Context) {
	count, err := a.auditService.ExportAndSendToTelegram()
	if err != nil {
		jsonMsg(c, err.Error(), err)
		return
	}
	jsonMsgObj(c, "Audit log sent to Telegram", gin.H{"sent": count}, nil)
}
