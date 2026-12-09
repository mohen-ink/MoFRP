package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"mofrp/internal/master/service"
	"mofrp/internal/master/store"
)

// --- Nodes ---

func sanitizeNodeForUser(u *store.User, n *store.Node) {
	if n == nil || (u != nil && u.Role == store.RoleAdmin) {
		return
	}
	n.Description = ""
	n.BindPort = 0
	n.Version = ""
	n.OSArch = ""
	n.ActiveConns = 0
	n.ActiveProxies = 0
	n.UpdateStatus = ""
	n.UpdateMessage = ""
	n.LastSeenAt = nil
	n.FrpsError = ""
	n.CPUPercent = 0
	n.CPUCores = 0
	n.MemUsedBytes = 0
	n.MemTotalBytes = 0
	n.MemPercent = 0
	n.DiskUsedBytes = 0
	n.DiskTotalBytes = 0
	n.DiskPercent = 0
	n.Load1 = 0
	n.Load5 = 0
	n.Load15 = 0
	n.UptimeSeconds = 0
	n.NetRxBps = 0
	n.NetTxBps = 0
}

func (s *Server) handleListNodes(c *gin.Context) {
	u := currentUser(c)
	nodes, err := s.Svc.ListAccessibleNodes(u)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	for i := range nodes {
		sanitizeNodeForUser(u, &nodes[i])
	}
	c.JSON(http.StatusOK, gin.H{"nodes": nodes})
}

func (s *Server) handleGetNode(c *gin.Context) {
	u := currentUser(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	var node store.Node
	if err := s.Svc.Store.DB.First(&node, id).Error; err != nil {
		writeServiceError(c, service.ErrNotFound)
		return
	}
	if !s.Svc.UserCanAccessNode(u, &node) {
		writeServiceError(c, service.ErrForbidden)
		return
	}
	sanitizeNodeForUser(u, &node)
	c.JSON(http.StatusOK, gin.H{"node": node})
}

func (s *Server) handleGetNodeLogs(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	limit := 200
	if raw := strings.TrimSpace(c.Query("lines")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	logs, err := s.Svc.FetchNodeLogs(id, limit)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"logs": logs})
}

func (s *Server) handleCreateNode(c *gin.Context) {
	actor := currentUser(c)
	var in service.NodeInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid json"})
		return
	}
	node, secret, err := s.Svc.CreateNode(actor.ID, actor.Username, in, c.ClientIP())
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"node":   node,
		"secret": secret,
	})
}

func (s *Server) handleUpdateNode(c *gin.Context) {
	actor := currentUser(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	var in service.NodeInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid json"})
		return
	}
	node, err := s.Svc.UpdateNode(actor.ID, actor.Username, id, in, c.ClientIP())
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"node": node})
}

func (s *Server) handleDeleteNode(c *gin.Context) {
	actor := currentUser(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	var cnt int64
	s.Svc.Store.DB.Model(&store.Tunnel{}).Where("node_id = ?", id).Count(&cnt)
	if cnt > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": fmt.Sprintf("node still has %d tunnels; delete or migrate them first", cnt)})
		return
	}
	s.Svc.Store.DB.Where("node_id = ?", id).Delete(&store.UserNodePermission{})
	s.Svc.Store.DB.Delete(&store.Node{}, id)
	s.Svc.Store.AddAudit(actor.ID, actor.Username, "node.delete", fmt.Sprintf("node#%d", id), "deleted", c.ClientIP())
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (s *Server) handleResetNodeSecret(c *gin.Context) {
	actor := currentUser(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	secret, err := s.Svc.ResetNodeSecret(actor.ID, actor.Username, id, c.ClientIP())
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"secret": secret})
}

func (s *Server) handleGetNodePermissions(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	var userIDs []uint
	s.Svc.Store.DB.Model(&store.UserNodePermission{}).Where("node_id = ?", id).Pluck("user_id", &userIDs)
	c.JSON(http.StatusOK, gin.H{"user_ids": userIDs})
}

func (s *Server) handleSetNodePermissions(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	var body struct {
		UserIDs []uint `json:"user_ids"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid json"})
		return
	}
	s.Svc.Store.DB.Where("node_id = ?", id).Delete(&store.UserNodePermission{})
	for _, uid := range body.UserIDs {
		_ = s.Svc.Store.DB.Create(&store.UserNodePermission{UserID: uid, NodeID: id}).Error
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// --- Clients ---

func (s *Server) handleListClients(c *gin.Context) {
	u := currentUser(c)
	var clients []store.Client
	q := s.Svc.Store.DB.Preload("User").Order("id desc")
	if u.Role != store.RoleAdmin || c.Query("mine") == "1" {
		q = q.Where("user_id = ?", u.ID)
	}
	if err := q.Find(&clients).Error; err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"clients": clients})
}

func (s *Server) handleUpdateClient(c *gin.Context) {
	u := currentUser(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	var client store.Client
	if err := s.Svc.Store.DB.First(&client, id).Error; err != nil {
		writeServiceError(c, service.ErrNotFound)
		return
	}
	if u.Role != store.RoleAdmin && client.UserID != u.ID {
		writeServiceError(c, service.ErrForbidden)
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.Name) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "name is required"})
		return
	}
	client.Name = strings.TrimSpace(body.Name)
	s.Svc.Store.DB.Save(&client)
	s.Svc.Store.DB.Preload("User").First(&client, client.ID)
	c.JSON(http.StatusOK, gin.H{"client": client})
}

func (s *Server) handleRevokeClient(c *gin.Context) {
	u := currentUser(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	if err := s.Svc.RevokeClientSession(u.ID, u.Username, u.Role == store.RoleAdmin, id, c.ClientIP()); err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (s *Server) handleDeleteClient(c *gin.Context) {
	u := currentUser(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	var client store.Client
	if err := s.Svc.Store.DB.First(&client, id).Error; err != nil {
		writeServiceError(c, service.ErrNotFound)
		return
	}
	if u.Role != store.RoleAdmin && client.UserID != u.ID {
		writeServiceError(c, service.ErrForbidden)
		return
	}
	s.Svc.Hub.KickClientImmediately(client.ID, "client deleted", true)
	s.Svc.Store.DB.Delete(&client)
	s.Svc.Store.AddAudit(u.ID, u.Username, "client.delete", fmt.Sprintf("client#%d (%s)", client.ID, client.Name), "deleted", c.ClientIP())
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// --- Tunnels ---

func (s *Server) handleListTunnels(c *gin.Context) {
	u := currentUser(c)
	var tunnels []store.Tunnel
	q := s.Svc.Store.DB.Preload("Node").Preload("User").Order("id desc")
	if u.Role != store.RoleAdmin || c.Query("mine") == "1" {
		q = q.Where("user_id = ?", u.ID)
	} else if uid := strings.TrimSpace(c.Query("user_id")); uid != "" {
		q = q.Where("user_id = ?", uid)
	}
	if nid := c.Query("node_id"); nid != "" {
		q = q.Where("node_id = ?", nid)
	}
	if err := q.Find(&tunnels).Error; err != nil {
		writeServiceError(c, err)
		return
	}
	for i := range tunnels {
		sanitizeNodeForUser(u, tunnels[i].Node)
	}
	c.JSON(http.StatusOK, gin.H{"tunnels": tunnels})
}

func (s *Server) handleCheckTunnelTarget(c *gin.Context) {
	u := currentUser(c)
	nodeID, _ := strconv.ParseUint(strings.TrimSpace(c.Query("node_id")), 10, 64)
	remotePort, _ := strconv.Atoi(strings.TrimSpace(c.Query("remote_port")))
	excludeID, _ := strconv.ParseUint(strings.TrimSpace(c.Query("exclude_id")), 10, 64)

	res, err := s.Svc.CheckTunnelTarget(u, service.TunnelCheckInput{
		NodeID:     uint(nodeID),
		Protocol:   c.Query("protocol"),
		RemotePort: remotePort,
		SubDomain:  c.Query("subdomain"),
		ExcludeID:  uint(excludeID),
	})
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func (s *Server) handleCreateTunnel(c *gin.Context) {
	u := currentUser(c)
	var in service.TunnelInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid json"})
		return
	}
	t, err := s.Svc.CreateTunnel(u, in, c.ClientIP())
	if err != nil {
		writeServiceError(c, err)
		return
	}
	s.Svc.Store.DB.Preload("Node").Preload("User").First(t, t.ID)
	sanitizeNodeForUser(u, t.Node)
	c.JSON(http.StatusCreated, gin.H{"tunnel": t})
}

func (s *Server) handleUpdateTunnel(c *gin.Context) {
	u := currentUser(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	var in service.TunnelInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid json"})
		return
	}
	t, err := s.Svc.UpdateTunnel(u, id, in, c.ClientIP())
	if err != nil {
		writeServiceError(c, err)
		return
	}
	s.Svc.Store.DB.Preload("Node").Preload("User").First(t, t.ID)
	sanitizeNodeForUser(u, t.Node)
	c.JSON(http.StatusOK, gin.H{"tunnel": t})
}

func (s *Server) handleToggleTunnel(c *gin.Context) {
	u := currentUser(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	var existing store.Tunnel
	if err := s.Svc.Store.DB.First(&existing, id).Error; err != nil {
		writeServiceError(c, service.ErrNotFound)
		return
	}
	next := !existing.Enabled
	t, err := s.Svc.UpdateTunnel(u, id, service.TunnelInput{
		BandwidthLimitMbps: -1,
		Enabled:            &next,
	}, c.ClientIP())
	if err != nil {
		writeServiceError(c, err)
		return
	}
	s.Svc.Store.DB.Preload("Node").Preload("User").First(t, t.ID)
	sanitizeNodeForUser(u, t.Node)
	c.JSON(http.StatusOK, gin.H{"tunnel": t})
}

func (s *Server) handleDeleteTunnel(c *gin.Context) {
	u := currentUser(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	if err := s.Svc.DeleteTunnel(u, id, c.ClientIP()); err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
