package controller

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/panel"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"

	"github.com/gin-gonic/gin"
)

type AdminController struct {
	adminService    panel.AdminService
	apiTokenService panel.ApiTokenService
	clientService   service.ClientService
	inboundService  service.InboundService
	serverService   service.ServerService
	xrayService     service.XrayService
}

func NewAdminController(g *gin.RouterGroup) *AdminController {
	a := &AdminController{}
	a.initRouter(g)
	return a
}

func (a *AdminController) initRouter(g *gin.RouterGroup) {
	g.GET("/current", a.current)
	g.GET("/backup", a.backupSelf)
	g.GET("/backup/:id", a.backupByAdminID)
	g.GET("/backupRequests", requireAdminPermission("admins", "update"), a.listBackupRequests)
	g.GET("/list", requireAdminPermission("admins", "view"), a.list)
	g.GET("/stats", requireAdminPermission("admins", "view"), a.stats)
	g.GET("/get/:id", requireAdminPermission("admins", "view"), a.get)

	g.POST("/add", requireAdminPermission("admins", "create"), a.add)
	g.POST("/update/:id", requireAdminPermission("admins", "update"), a.update)
	g.POST("/del/:id", requireAdminPermission("admins", "delete"), a.del)
	g.POST("/enable/:id", requireAdminPermission("admins", "update"), a.enable)
	g.POST("/disable/:id", requireAdminPermission("admins", "update"), a.disable)
	g.POST("/resetUsage/:id", requireAdminPermission("admins", "resetUsage"), a.resetUsage)
	g.POST("/users/disableActive/:id", requireAdminPermission("users", "update"), a.disableActiveUsers)
	g.POST("/users/activateDisabled/:id", requireAdminPermission("users", "update"), a.activateDisabledUsers)
	g.POST("/users/removeAll/:id", requireAdminPermission("users", "delete"), a.removeAllUsers)
	g.POST("/users/syncInbounds/:id", requireAdminPermission("users", "update"), a.syncInboundsUsers)
	g.POST("/backupPermission/:id", requireAdminPermission("admins", "update"), a.setBackupPermission)
	g.POST("/backupRequest", a.requestBackupSelf)
	g.POST("/botToken/:id", requireAdminPermission("admins", "update"), a.issueBotToken)
}

func (a *AdminController) current(c *gin.Context) {
	user, role, ok := loginActiveAdminRole(c)
	if !ok {
		return
	}

	jsonObj(c, gin.H{
		"id":            user.Id,
		"username":      user.Username,
		"status":        user.Status,
		"roleId":        user.RoleId,
		"role_id":       user.RoleId,
		"profileTitle":        user.ProfileTitle,
		"profile_title":       user.ProfileTitle,
		"canDownloadBackup":     user.CanDownloadBackup || role.OwnerRole,
		"can_download_backup":   user.CanDownloadBackup || role.OwnerRole,
		"backupRequestStatus":   user.BackupRequestStatus,
		"backup_request_status": user.BackupRequestStatus,
		"backupRequestedAt":     user.BackupRequestedAt,
		"permissions":         role.PermissionsJSON,
		"limits":        role.LimitsJSON,
		"features":      role.FeaturesJSON,
		"access":        role.AccessJSON,
		"role": gin.H{
			"id":          role.Id,
			"name":        role.Name,
			"slug":        role.Slug,
			"is_owner":    role.OwnerRole,
			"ownerRole":   role.OwnerRole,
			"owner_role":  role.OwnerRole,
			"permissions": role.PermissionsJSON,
			"limits":      role.LimitsJSON,
			"features":    role.FeaturesJSON,
			"access":      role.AccessJSON,
		},
	}, nil)
}

func (a *AdminController) list(c *gin.Context) {
	rows, err := a.adminService.List()
	jsonObj(c, rows, err)
}

func (a *AdminController) stats(c *gin.Context) {
	stats, err := a.adminService.Stats()
	jsonObj(c, stats, err)
}

func (a *AdminController) get(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "get"), err)
		return
	}
	row, err := a.adminService.Get(id)
	jsonObj(c, row, err)
}

func (a *AdminController) add(c *gin.Context) {
	var payload panel.AdminPayload
	if err := c.ShouldBindJSON(&payload); err != nil {
		jsonMsg(c, "create admin", err)
		return
	}
	row, err := a.adminService.Create(payload)
	if err != nil {
		jsonMsg(c, "create admin", err)
		return
	}
	// Automatically provision a dedicated delegated Bot API Token for non-owner admins
	// so they can connect their own Telegram bot with strict ownership & quota enforcement.
	if row != nil && row.Id > 0 && row.RoleSlug != "owner" {
		creatorID := 0
		if u := session.GetLoginUser(c); u != nil {
			creatorID = u.Id
		}
		_, _ = a.apiTokenService.CreateWithOptions(panel.ApiTokenCreateOptions{
			Name:             "bot-" + row.Username,
			Kind:             model.ApiTokenKindDelegated,
			SubjectAdminId:   row.Id,
			CreatedByAdminId: creatorID,
			Scopes: []string{
				panel.ApiTokenScopeClientsRead,
				panel.ApiTokenScopeClientsCreate,
				panel.ApiTokenScopeCustomPanelManage,
			},
		})
	}
	jsonMsgObj(c, "create admin", row, nil)
}

func (a *AdminController) update(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "get"), err)
		return
	}
	var payload panel.AdminPayload
	if err := c.ShouldBindJSON(&payload); err != nil {
		jsonMsg(c, "update admin", err)
		return
	}
	row, err := a.adminService.Update(id, payload)
	if err != nil {
		jsonMsg(c, "update admin", err)
		return
	}
	jsonMsgObj(c, "update admin", row, nil)
}

func (a *AdminController) del(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "get"), err)
		return
	}
	err = a.adminService.Delete(id)
	if err == nil {
		notifyClientsChanged()
	}
	jsonMsg(c, "delete admin", err)
}

func (a *AdminController) enable(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "get"), err)
		return
	}
	jsonMsg(c, "enable admin", a.adminService.SetEnabled(id, true))
}

func (a *AdminController) disable(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "get"), err)
		return
	}
	jsonMsg(c, "disable admin", a.adminService.SetEnabled(id, false))
}

func (a *AdminController) resetUsage(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "get"), err)
		return
	}
	jsonMsg(c, "reset admin usage", a.adminService.ResetUsage(id))
}

func (a *AdminController) disableActiveUsers(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "get"), err)
		return
	}
	count, err := a.adminService.DisableAllActiveUsers(id)
	jsonObj(c, gin.H{"count": count}, err)
}

func (a *AdminController) activateDisabledUsers(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "get"), err)
		return
	}
	count, err := a.adminService.ActivateAllDisabledUsers(id)
	jsonObj(c, gin.H{"count": count}, err)
}

func (a *AdminController) removeAllUsers(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "get"), err)
		return
	}
	deleted, err := a.adminService.RemoveAllUsers(id)
	jsonObj(c, gin.H{"count": deleted, "deleted": deleted}, err)
}

func (a *AdminController) syncInboundsUsers(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "get"), err)
		return
	}
	var req struct {
		InboundIds []int  `json:"inboundIds"`
		Action     string `json:"action"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, "sync inbounds", err)
		return
	}
	res, err := a.clientService.SyncInboundsForAdminWithRole(&a.inboundService, id, req.InboundIds, req.Action)
	if err != nil {
		jsonMsg(c, "sync inbounds", err)
		return
	}
	if res.NeedRestart {
		a.xrayService.SetToNeedRestart()
	}
	if res.Count > 0 {
		notifyClientsChanged()
	}
	jsonObj(c, gin.H{
		"count":       res.Count,
		"action":      req.Action,
		"roleUpdated": res.RoleUpdated,
		"roleName":    res.RoleName,
	}, nil)
}

func (a *AdminController) backupSelf(c *gin.Context) {
	user, role, ok := loginActiveAdminRole(c)
	if !ok {
		return
	}
	if !role.OwnerRole && !user.CanDownloadBackup {
		pureJsonMsg(c, http.StatusForbidden, false, "database backup download is not approved by administrator")
		return
	}
	a.streamAdminBackup(c, user.Id)
}

func (a *AdminController) backupByAdminID(c *gin.Context) {
	user, role, ok := loginActiveAdminRole(c)
	if !ok {
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "get"), err)
		return
	}
	if !role.OwnerRole && !roleAllowsPermission(role, "admins", "view") && !(id == user.Id && user.CanDownloadBackup) {
		pureJsonMsg(c, http.StatusForbidden, false, "admins.view permission or backup approval required")
		return
	}
	a.streamAdminBackup(c, id)
}

func (a *AdminController) streamAdminBackup(c *gin.Context, adminID int) {
	data, filename, err := a.serverService.ExportAdminDB(adminID)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.index.getDatabaseError"), err)
		return
	}
	if !filenameRegex.MatchString(filename) {
		_ = c.AbortWithError(http.StatusBadRequest, fmt.Errorf("invalid filename"))
		return
	}
	c.Header("Content-Type", "application/octet-stream")
	c.Header("Content-Disposition", "attachment; filename="+filename)
	_, _ = c.Writer.Write(data)
}

func (a *AdminController) setBackupPermission(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "get"), err)
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, "set backup permission", err)
		return
	}
	if err := a.adminService.SetBackupPermission(id, req.Enabled); err != nil {
		jsonMsg(c, "set backup permission", err)
		return
	}
	jsonObj(c, gin.H{"id": id, "canDownloadBackup": req.Enabled}, nil)
}

func (a *AdminController) requestBackupSelf(c *gin.Context) {
	user, role, ok := loginActiveAdminRole(c)
	if !ok {
		return
	}
	if role.OwnerRole {
		jsonObj(c, gin.H{"status": "approved"}, nil)
		return
	}
	status, err := a.adminService.RequestBackup(user.Id)
	if err != nil {
		jsonMsg(c, "request backup", err)
		return
	}
	jsonObj(c, gin.H{"status": status}, nil)
}

func (a *AdminController) listBackupRequests(c *gin.Context) {
	rows, err := a.adminService.ListPendingBackupRequests()
	jsonObj(c, rows, err)
}

func (a *AdminController) issueBotToken(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "get"), err)
		return
	}
	target, err := a.adminService.Get(id)
	if err != nil || target == nil {
		jsonMsg(c, "admin not found", err)
		return
	}
	creatorID := 0
	if u := session.GetLoginUser(c); u != nil {
		creatorID = u.Id
	}
	var view *panel.ApiTokenView
	if target.RoleSlug == "owner" {
		view, err = a.apiTokenService.CreateWithOptions(panel.ApiTokenCreateOptions{
			Name:             "bot-" + target.Username,
			Kind:             model.ApiTokenKindService,
			CreatedByAdminId: creatorID,
		})
	} else {
		view, err = a.apiTokenService.CreateWithOptions(panel.ApiTokenCreateOptions{
			Name:             "bot-" + target.Username,
			Kind:             model.ApiTokenKindDelegated,
			SubjectAdminId:   target.Id,
			CreatedByAdminId: creatorID,
			Scopes: []string{
				panel.ApiTokenScopeClientsRead,
				panel.ApiTokenScopeClientsCreate,
				panel.ApiTokenScopeCustomPanelManage,
			},
		})
	}
	if err != nil {
		jsonMsg(c, "issue bot token", err)
		return
	}
	jsonObj(c, view, nil)
}
