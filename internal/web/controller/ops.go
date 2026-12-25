package controller

import (
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"

	"github.com/gin-gonic/gin"
)

type OpsController struct {
	healthService    service.OpsHealthService
	inspectorService service.OpsOutboundInspectorService
	antiAbuseService service.OpsAntiAbuseService
	domainService    service.OpsDomainService
	deviceService    service.DeviceMonitorService
}

func NewOpsController(g *gin.RouterGroup) *OpsController {
	a := &OpsController{}
	a.initRouter(g)
	return a
}

func (a *OpsController) initRouter(g *gin.RouterGroup) {
	auth := requireOwnerAdminMiddleware()

	// 1. Fleet Health & Auto-Failover
	g.GET("/health/snapshot", auth, a.healthSnapshot)
	g.POST("/health/failover", auth, a.saveFailover)
	g.POST("/health/switch", auth, a.switchOutbound)
	g.POST("/health/checkNow", auth, a.runFailoverNow)

	// 2. Outbound & Unlock Inspector + Visual Load Balancer
	g.POST("/outbound/inspect", auth, a.inspectOutbound)
	g.GET("/balancers", auth, a.listBalancers)
	g.POST("/balancers", auth, a.upsertBalancer)
	g.DELETE("/balancers/:tag", auth, a.deleteBalancer)

	// 3. Anti-Abuse & Live Connections
	g.GET("/abuse/snapshot", auth, a.abuseSnapshot)
	g.POST("/abuse/config", auth, a.saveAbuseConfig)
	g.POST("/abuse/checkNow", auth, a.runAbuseCheckNow)
	g.POST("/abuse/unban", auth, a.unbanClient)

	// 4. Domain & Clean IP Manager
	g.GET("/domains", auth, a.listDomains)
	g.POST("/domains", auth, a.saveDomains)
	g.POST("/domains/checkSSL", auth, a.checkDomainSSL)
	g.POST("/domains/swap", auth, a.swapDomain)
	g.GET("/cleanIPs", auth, a.getCleanIPs)
	g.POST("/cleanIPs", auth, a.saveCleanIPs)

	// 5. Sub & Device Monitor
	g.GET("/devices/snapshot", auth, a.deviceSnapshot)
	g.DELETE("/devices/:id", auth, a.deleteDevice)
}

func (a *OpsController) healthSnapshot(c *gin.Context) {
	snap, err := a.healthService.GetFleetHealthSnapshot()
	jsonObj(c, snap, err)
}

func (a *OpsController) saveFailover(c *gin.Context) {
	var cfg service.OpsFailoverConfig
	if err := c.ShouldBindJSON(&cfg); err != nil {
		jsonMsg(c, "invalid request", err)
		return
	}
	err := a.healthService.SaveFailoverConfig(cfg)
	if err != nil {
		jsonMsg(c, err.Error(), err)
		return
	}
	jsonMsgObj(c, "Failover config saved", a.healthService.GetFailoverConfig(), nil)
}

func (a *OpsController) switchOutbound(c *gin.Context) {
	var req struct {
		FromTag string `json:"fromTag"`
		ToTag   string `json:"toTag"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, "invalid request", err)
		return
	}
	changed, err := a.healthService.SwitchOutboundRouting(req.FromTag, req.ToTag)
	if err != nil {
		jsonMsg(c, err.Error(), err)
		return
	}
	jsonMsgObj(c, "Routing switched", gin.H{"changedRules": changed}, nil)
}

func (a *OpsController) runFailoverNow(c *gin.Context) {
	a.healthService.RunFailoverCheck()
	snap, err := a.healthService.GetFleetHealthSnapshot()
	jsonMsgObj(c, "Health check completed", snap, err)
}

func (a *OpsController) inspectOutbound(c *gin.Context) {
	var req struct {
		Tag string `json:"tag"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, "invalid request", err)
		return
	}
	res, err := a.inspectorService.InspectOutbound(req.Tag)
	jsonObj(c, res, err)
}

func (a *OpsController) listBalancers(c *gin.Context) {
	rows, err := a.inspectorService.ListBalancers()
	jsonObj(c, rows, err)
}

func (a *OpsController) upsertBalancer(c *gin.Context) {
	var req service.OpsBalancerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, "invalid request", err)
		return
	}
	if err := a.inspectorService.UpsertBalancer(req); err != nil {
		jsonMsg(c, err.Error(), err)
		return
	}
	rows, _ := a.inspectorService.ListBalancers()
	jsonMsgObj(c, "Balancer saved", rows, nil)
}

func (a *OpsController) deleteBalancer(c *gin.Context) {
	if err := a.inspectorService.DeleteBalancer(c.Param("tag")); err != nil {
		jsonMsg(c, err.Error(), err)
		return
	}
	rows, _ := a.inspectorService.ListBalancers()
	jsonMsgObj(c, "Balancer deleted", rows, nil)
}

func (a *OpsController) abuseSnapshot(c *gin.Context) {
	snap, err := a.antiAbuseService.GetLiveAbuseSnapshot()
	jsonObj(c, snap, err)
}

func (a *OpsController) saveAbuseConfig(c *gin.Context) {
	var cfg service.OpsAntiAbuseConfig
	if err := c.ShouldBindJSON(&cfg); err != nil {
		jsonMsg(c, "invalid request", err)
		return
	}
	if err := a.antiAbuseService.SaveConfig(cfg); err != nil {
		jsonMsg(c, err.Error(), err)
		return
	}
	jsonMsgObj(c, "Anti-abuse config saved", a.antiAbuseService.GetConfig(), nil)
}

func (a *OpsController) runAbuseCheckNow(c *gin.Context) {
	a.antiAbuseService.RunAntiAbuseCheck()
	snap, err := a.antiAbuseService.GetLiveAbuseSnapshot()
	jsonMsgObj(c, "Anti-abuse check completed", snap, err)
}

func (a *OpsController) unbanClient(c *gin.Context) {
	var req struct {
		Email string `json:"email"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, "invalid request", err)
		return
	}
	if err := a.antiAbuseService.UnbanClient(req.Email); err != nil {
		jsonMsg(c, err.Error(), err)
		return
	}
	jsonMsg(c, "Client unbanned", nil)
}

func (a *OpsController) listDomains(c *gin.Context) {
	jsonObj(c, a.domainService.ListDomains(), nil)
}

func (a *OpsController) saveDomains(c *gin.Context) {
	var items []service.OpsDomainEntry
	if err := c.ShouldBindJSON(&items); err != nil {
		jsonMsg(c, "invalid request", err)
		return
	}
	if err := a.domainService.SaveDomains(items); err != nil {
		jsonMsg(c, err.Error(), err)
		return
	}
	jsonMsgObj(c, "Domains saved", a.domainService.ListDomains(), nil)
}

func (a *OpsController) checkDomainSSL(c *gin.Context) {
	var req struct {
		Domain string `json:"domain"`
		Port   int    `json:"port"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, "invalid request", err)
		return
	}
	items, err := a.domainService.CheckAndUpdateDomainSSL(req.Domain, req.Port)
	jsonMsgObj(c, "SSL checked", items, err)
}

func (a *OpsController) swapDomain(c *gin.Context) {
	var req struct {
		OldDomain string `json:"oldDomain"`
		NewDomain string `json:"newDomain"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, "invalid request", err)
		return
	}
	res, err := a.domainService.SwapDomain(req.OldDomain, req.NewDomain)
	if err != nil {
		jsonMsg(c, err.Error(), err)
		return
	}
	jsonMsgObj(c, "Domain swapped", res, nil)
}

func (a *OpsController) getCleanIPs(c *gin.Context) {
	jsonObj(c, a.domainService.GetCleanIPConfig(), nil)
}

func (a *OpsController) saveCleanIPs(c *gin.Context) {
	var cfg service.OpsCleanIPConfig
	if err := c.ShouldBindJSON(&cfg); err != nil {
		jsonMsg(c, "invalid request", err)
		return
	}
	if err := a.domainService.SaveCleanIPConfig(cfg); err != nil {
		jsonMsg(c, err.Error(), err)
		return
	}
	jsonMsgObj(c, "Clean IP config saved", a.domainService.GetCleanIPConfig(), nil)
}

func (a *OpsController) deviceSnapshot(c *gin.Context) {
	snap, err := a.deviceService.GetSnapshot(c.Query("q"))
	jsonObj(c, snap, err)
}

func (a *OpsController) deleteDevice(c *gin.Context) {
	var id int
	if _, err := parseUintParam(c.Param("id"), &id); err != nil || id <= 0 {
		jsonMsg(c, "invalid id", err)
		return
	}
	err := a.deviceService.DeleteTelemetry(id)
	jsonMsg(c, "Device entry deleted", err)
}

func parseUintParam(raw string, out *int) (int, error) {
	v := 0
	for _, ch := range raw {
		if ch < '0' || ch > '9' {
			return 0, gin.Error{}
		}
		v = v*10 + int(ch-'0')
	}
	*out = v
	return v, nil
}
