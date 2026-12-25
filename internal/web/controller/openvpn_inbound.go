package controller

import (
	"strconv"

	"github.com/mhsanaei/3x-ui/v3/internal/web/service"

	"github.com/gin-gonic/gin"
)

type OpenVPNInboundController struct {
	svc    service.OpenVPNInboundService
	outSvc service.OpenVPNOutboundService
}

func NewOpenVPNInboundController(g *gin.RouterGroup) *OpenVPNInboundController {
	a := &OpenVPNInboundController{}
	a.initRouter(g)
	return a
}

func (a *OpenVPNInboundController) initRouter(g *gin.RouterGroup) {
	auth := requireOwnerAdminMiddleware()
	g.GET("/list", auth, a.list)
	g.POST("/add", auth, a.add)
	g.POST("/update/:id", auth, a.update)
	g.POST("/del/:id", auth, a.del)
	g.POST("/start/:id", auth, a.start)
	g.POST("/stop/:id", auth, a.stop)
	g.GET("/:id/clients", auth, a.listClients)
	g.POST("/:id/clients/add", auth, a.addClient)
	g.POST("/clients/update/:clientId", auth, a.updateClient)
	g.POST("/clients/del/:clientId", auth, a.delClient)
	g.GET("/clients/:clientId/ovpn", auth, a.getClientOVPN)
	g.POST("/:id/switchCloudflareIP", auth, a.switchCloudflareIP)
	g.GET("/livePeers", auth, a.livePeers)
}

func (a *OpenVPNInboundController) list(c *gin.Context) {
	items, installed, err := a.svc.List()
	if err != nil {
		jsonMsg(c, err.Error(), err)
		return
	}
	outs, _, _ := a.outSvc.List()
	jsonObj(c, gin.H{
		"items":           items,
		"outbounds":       outs,
		"binaryInstalled": installed,
	}, nil)
}

func (a *OpenVPNInboundController) add(c *gin.Context) {
	var req service.OpenVPNInboundRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, "invalid request", err)
		return
	}
	view, err := a.svc.Create(req)
	jsonMsgObj(c, "OpenVPN inbound created", view, err)
}

func (a *OpenVPNInboundController) update(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, "invalid id", err)
		return
	}
	var req service.OpenVPNInboundRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, "invalid request", err)
		return
	}
	view, err := a.svc.Update(id, req)
	jsonMsgObj(c, "OpenVPN inbound updated", view, err)
}

func (a *OpenVPNInboundController) del(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, "invalid id", err)
		return
	}
	err = a.svc.Delete(id)
	jsonMsg(c, "OpenVPN inbound deleted", err)
}

func (a *OpenVPNInboundController) start(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, "invalid id", err)
		return
	}
	view, err := a.svc.Start(id)
	jsonMsgObj(c, "OpenVPN inbound started", view, err)
}

func (a *OpenVPNInboundController) stop(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, "invalid id", err)
		return
	}
	err = a.svc.Stop(id)
	jsonMsg(c, "OpenVPN inbound stopped", err)
}

func (a *OpenVPNInboundController) listClients(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, "invalid id", err)
		return
	}
	items, err := a.svc.ListClients(id)
	jsonObj(c, items, err)
}

func (a *OpenVPNInboundController) addClient(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, "invalid id", err)
		return
	}
	var req service.OpenVPNInboundClientRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, "invalid request", err)
		return
	}
	cli, err := a.svc.AddClient(id, req)
	jsonMsgObj(c, "OpenVPN client created", cli, err)
}

func (a *OpenVPNInboundController) updateClient(c *gin.Context) {
	cid, err := strconv.Atoi(c.Param("clientId"))
	if err != nil {
		jsonMsg(c, "invalid clientId", err)
		return
	}
	var req service.OpenVPNInboundClientRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, "invalid request", err)
		return
	}
	cli, err := a.svc.UpdateClient(cid, req)
	jsonMsgObj(c, "OpenVPN client updated", cli, err)
}

func (a *OpenVPNInboundController) delClient(c *gin.Context) {
	cid, err := strconv.Atoi(c.Param("clientId"))
	if err != nil {
		jsonMsg(c, "invalid clientId", err)
		return
	}
	err = a.svc.DeleteClient(cid)
	jsonMsg(c, "OpenVPN client deleted", err)
}

func (a *OpenVPNInboundController) getClientOVPN(c *gin.Context) {
	cid, err := strconv.Atoi(c.Param("clientId"))
	if err != nil {
		jsonMsg(c, "invalid clientId", err)
		return
	}
	profile, err := a.svc.GetClientOVPN(cid, c.Request.Host)
	jsonObj(c, profile, err)
}

func (a *OpenVPNInboundController) switchCloudflareIP(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, "invalid id", err)
		return
	}
	var req struct {
		NewIP        string `json:"newIp"`
		CFZoneID     string `json:"cfZoneId"`
		CFRecordName string `json:"cfRecordName"`
		CFAPIToken   string `json:"cfApiToken"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, "invalid request", err)
		return
	}
	err = a.svc.SwitchTunnelCloudflareIP(id, req.NewIP, req.CFZoneID, req.CFRecordName, req.CFAPIToken)
	jsonMsg(c, "Cloudflare tunnel DNS updated", err)
}

func (a *OpenVPNInboundController) livePeers(c *gin.Context) {
	jsonObj(c, a.svc.ListLivePeers(), nil)
}
