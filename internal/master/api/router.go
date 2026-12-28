package api

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"mofrp/internal/master/service"
	"mofrp/internal/master/store"
	"mofrp/pkg/protocol"
)

const (
	ctxUserKey = "mofrp_user"
)

var wsUpgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

type Server struct {
	Svc   *service.MasterService
	DevUI bool
}

func NewServer(svc *service.MasterService, devUI bool) *Server {
	return &Server{Svc: svc, DevUI: devUI}
}

func (s *Server) Engine() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(corsMiddleware())

	// Public & Auth APIs
	api := r.Group("/api")
	{
		api.GET("/health", func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{"status": "ok", "time": time.Now().Unix()})
		})
		api.GET("/public/settings", s.handlePublicSettings)
		api.POST("/auth/login", s.handleLogin)
		api.POST("/auth/register", s.handleRegister)
		api.POST("/auth/client-login", s.handleClientLogin)
		api.POST("/auth/client-refresh", s.handleClientRefresh)
	}

	// Authenticated APIs (Web UI & Tauri Desktop)
	authed := api.Group("")
	authed.Use(s.authMiddleware())
	{
		authed.GET("/auth/me", s.handleMe)
		authed.PUT("/auth/profile", s.handleUpdateProfile)
		authed.PUT("/auth/password", s.handleChangePassword)
		authed.GET("/dashboard", s.handleDashboard)

		// Nodes (read for all accessible, write for admin)
		authed.GET("/nodes", s.handleListNodes)
		authed.GET("/nodes/:id", s.handleGetNode)

		// Clients
		authed.GET("/clients", s.handleListClients)
		authed.PUT("/clients/:id", s.handleUpdateClient)
		authed.POST("/clients/:id/revoke", s.handleRevokeClient)
		authed.DELETE("/clients/:id", s.handleDeleteClient)

		// Tunnels
		authed.GET("/tunnels", s.handleListTunnels)
		authed.GET("/tunnels/check", s.handleCheckTunnelTarget)
		authed.POST("/tunnels", s.handleCreateTunnel)
		authed.PUT("/tunnels/:id", s.handleUpdateTunnel)
		authed.POST("/tunnels/:id/toggle", s.handleToggleTunnel)
		authed.DELETE("/tunnels/:id", s.handleDeleteTunnel)

		// Admin-only routes
		admin := authed.Group("")
		admin.Use(adminMiddleware())
		{
			admin.POST("/nodes", s.handleCreateNode)
			admin.PUT("/nodes/:id", s.handleUpdateNode)
			admin.DELETE("/nodes/:id", s.handleDeleteNode)
			admin.POST("/nodes/:id/reset-secret", s.handleResetNodeSecret)
			admin.POST("/nodes/:id/update", s.handleNodeOTAUpdate)
			admin.GET("/nodes/:id/logs", s.handleGetNodeLogs)
			admin.GET("/nodes/:id/permissions", s.handleGetNodePermissions)
			admin.PUT("/nodes/:id/permissions", s.handleSetNodePermissions)

			admin.GET("/dns-providers", s.handleListDNSProviders)
			admin.POST("/dns-providers", s.handleCreateDNSProvider)
			admin.DELETE("/dns-providers/:id", s.handleDeleteDNSProvider)

			admin.GET("/certificates", s.handleListCertificates)
			admin.POST("/certificates/issue", s.handleIssueCertificate)
			admin.POST("/certificates/manual", s.handleUploadManualCertificate)
			admin.POST("/certificates/:id/renew", s.handleRenewCertificate)
			admin.DELETE("/certificates/:id", s.handleDeleteCertificate)

			admin.GET("/system/version", s.handleSystemVersion)
			admin.GET("/system/update/check", s.handleCheckUpdate)
			admin.POST("/system/update/sync", s.handleSyncDownloads)
			admin.POST("/system/update/master", s.handleSelfUpdateMaster)
			admin.GET("/system/downloads", s.handleListDownloads)

			admin.GET("/users", s.handleListUsers)
			admin.POST("/users", s.handleCreateUser)
			admin.PUT("/users/:id", s.handleUpdateUser)
			admin.DELETE("/users/:id", s.handleDeleteUser)
			admin.POST("/users/:id/reset-traffic", s.handleResetUserTraffic)
			admin.POST("/users/:id/add-traffic", s.handleAddUserTraffic)
			admin.POST("/users/:id/launch-code", s.handleGenerateUserLaunchCode)

			admin.GET("/invites", s.handleListInvites)
			admin.POST("/invites", s.handleCreateInvite)
			admin.DELETE("/invites/:id", s.handleDeleteInvite)

			admin.GET("/settings", s.handleGetSettings)
			admin.PUT("/settings", s.handleUpdateSettings)
			admin.GET("/audit-logs", s.handleListAuditLogs)
		}
	}

	// Public built-in downloads & Linux node one-click installer
	r.GET("/downloads/:filename", s.handleDownloadAsset)
	r.GET("/install-node.sh", s.handleInstallNodeScript)

	// WebSocket control channels
	r.GET("/ws/node", s.handleNodeWS)
	r.GET("/ws/client", s.handleClientWS)
	r.GET("/ws/ui", s.handleUIWS)

	// Embedded React Web UI
	if !s.DevUI {
		s.mountEmbeddedUI(r)
	}

	return r
}

func corsMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Client-Token")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

func (s *Server) authMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		token := extractBearer(c)
		if token == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing authorization token"})
			return
		}
		claims, err := s.Svc.ParseJWT(token)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired token"})
			return
		}
		var user store.User
		if err := s.Svc.Store.DB.First(&user, claims.UserID).Error; err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "user not found"})
			return
		}
		if user.Status != store.UserStatusActive {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "account disabled"})
			return
		}
		c.Set(ctxUserKey, &user)
		c.Next()
	}
}

func adminMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := currentUser(c)
		if u == nil || u.Role != store.RoleAdmin {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "admin permission required"})
			return
		}
		c.Next()
	}
}

func currentUser(c *gin.Context) *store.User {
	v, ok := c.Get(ctxUserKey)
	if !ok {
		return nil
	}
	u, _ := v.(*store.User)
	return u
}

func extractBearer(c *gin.Context) string {
	auth := c.GetHeader("Authorization")
	if strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	}
	if q := c.Query("token"); q != "" {
		return q
	}
	return ""
}

func writeServiceError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrUnauthorized):
		c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
	case errors.Is(err, service.ErrForbidden), errors.Is(err, service.ErrRegistrationClosed):
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
	case errors.Is(err, service.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, service.ErrConflict):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	case errors.Is(err, service.ErrQuotaExceeded):
		c.JSON(http.StatusTooManyRequests, gin.H{"error": err.Error()})
	case errors.Is(err, service.ErrBadRequest):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}

func parseUintParam(c *gin.Context, name string) (uint, bool) {
	v, err := strconv.ParseUint(c.Param(name), 10, 64)
	if err != nil || v == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid " + name})
		return 0, false
	}
	return uint(v), true
}

// --- WebSocket Handlers ---

func (s *Server) handleNodeWS(c *gin.Context) {
	nodeIDStr := c.Query("node_id")
	if nodeIDStr == "" {
		nodeIDStr = c.GetHeader("X-Node-ID")
	}
	secret := c.Query("secret")
	if secret == "" {
		secret = extractBearer(c)
	}
	nodeID, err := strconv.ParseUint(nodeIDStr, 10, 64)
	if err != nil || nodeID == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid node_id"})
		return
	}
	node, err := s.Svc.VerifyNodeAuth(uint(nodeID), secret)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "node authentication failed"})
		return
	}

	conn, err := wsUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	peer := s.Svc.Hub.RegisterNode(node.ID, conn)
	defer s.Svc.Hub.UnregisterNode(node.ID, peer)

	for {
		_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		var env protocol.Envelope
		if err := conn.ReadJSON(&env); err != nil {
			return
		}
		switch env.Type {
		case protocol.TypeNodeHello:
			var p protocol.NodeHelloPayload
			if json.Unmarshal(env.Payload, &p) == nil {
				if p.ProtocolVersion != 0 && p.ProtocolVersion != protocol.ProtocolVersion {
					log.Printf("[master] node #%d hello uses protocol v%d (master v%d); continuing in compatibility mode",
						node.ID, p.ProtocolVersion, protocol.ProtocolVersion)
				}
				now := time.Now()
				s.Svc.Store.DB.Model(&store.Node{}).Where("id = ?", node.ID).Updates(map[string]any{
					"version":        p.Version,
					"os_arch":        p.OSArch,
					"update_status":  "",
					"update_message": "",
					"last_seen_at":   now,
				})
				s.Svc.Hub.BroadcastUI(protocol.TypeUINodeStatus, map[string]any{
					"node_id": node.ID,
					"status":  store.NodeStatusOnline,
					"version": p.Version,
				})
			}
		case protocol.TypeRPCReply:
			var rep protocol.RPCReply
			if json.Unmarshal(env.Payload, &rep) == nil {
				s.Svc.Hub.DeliverNodeReply(env.ReqID, rep)
			}
		case protocol.TypeNodeHeartbeat:
			var p protocol.NodeHeartbeatPayload
			if json.Unmarshal(env.Payload, &p) == nil {
				now := time.Now()
				updates := map[string]any{
					"active_conns":   p.ActiveConns,
					"active_proxies": p.ActiveProxy,
					"last_seen_at":   now,
				}
				if p.FrpsStatus != "" {
					updates["frps_status"] = p.FrpsStatus
					updates["frps_error"] = p.FrpsError
				}
				if p.Health != nil {
					updates["cpu_percent"] = p.Health.CPUPercent
					updates["cpu_cores"] = p.Health.CPUCores
					updates["mem_used_bytes"] = p.Health.MemUsedBytes
					updates["mem_total_bytes"] = p.Health.MemTotalBytes
					updates["mem_percent"] = p.Health.MemPercent
					updates["disk_used_bytes"] = p.Health.DiskUsedBytes
					updates["disk_total_bytes"] = p.Health.DiskTotalBytes
					updates["disk_percent"] = p.Health.DiskPercent
					updates["load1"] = p.Health.Load1
					updates["load5"] = p.Health.Load5
					updates["load15"] = p.Health.Load15
					updates["uptime_seconds"] = p.Health.UptimeSeconds
					updates["net_rx_bps"] = p.Health.NetRxBps
					updates["net_tx_bps"] = p.Health.NetTxBps
				}
				s.Svc.Store.DB.Model(&store.Node{}).Where("id = ?", node.ID).Updates(updates)
				s.Svc.Hub.BroadcastUI(protocol.TypeUINodeStatus, map[string]any{
					"node_id":     node.ID,
					"status":      store.NodeStatusOnline,
					"frps_status": p.FrpsStatus,
					"frps_error":  p.FrpsError,
				})
			}
		case protocol.TypeAuthLogin:
			var req protocol.AuthLoginReq
			if err := json.Unmarshal(env.Payload, &req); err == nil {
				req.NodeID = node.ID
				resp := s.Svc.ValidateFrpLogin(req)
				_ = s.Svc.Hub.ReplyToPeer(peer, env.ReqID, true, "", resp)
			}
		case protocol.TypeAuthNewProxy:
			var req protocol.AuthNewProxyReq
			if err := json.Unmarshal(env.Payload, &req); err == nil {
				req.NodeID = node.ID
				resp := s.Svc.ValidateFrpNewProxy(req)
				_ = s.Svc.Hub.ReplyToPeer(peer, env.ReqID, true, "", resp)
			}
		case protocol.TypeAuthPing:
			var req protocol.AuthPingReq
			if err := json.Unmarshal(env.Payload, &req); err == nil {
				resp := s.Svc.ValidateFrpKeepAlive(node.ID, req.User, req.RunID)
				_ = s.Svc.Hub.ReplyToPeer(peer, env.ReqID, true, "", resp)
			}
		case protocol.TypeAuthNewWorkConn:
			var req protocol.AuthNewWorkConnReq
			if err := json.Unmarshal(env.Payload, &req); err == nil {
				resp := s.Svc.ValidateFrpKeepAlive(node.ID, req.User, req.RunID)
				_ = s.Svc.Hub.ReplyToPeer(peer, env.ReqID, true, "", resp)
			}
		case protocol.TypeEventCloseProxy:
			var ev protocol.EventCloseProxyPayload
			if json.Unmarshal(env.Payload, &ev) == nil {
				ev.NodeID = node.ID
				s.Svc.HandleCloseProxy(ev)
			}
		case protocol.TypeTrafficReport:
			var rep protocol.TrafficReportPayload
			if json.Unmarshal(env.Payload, &rep) == nil {
				rep.NodeID = node.ID
				s.Svc.HandleTrafficReport(rep)
			}
		case protocol.TypeNodeUpdateStatus:
			var st protocol.NodeUpdateStatusPayload
			if json.Unmarshal(env.Payload, &st) == nil {
				s.Svc.Store.DB.Model(&store.Node{}).Where("id = ?", node.ID).Updates(map[string]any{
					"update_status":  st.Status,
					"update_message": st.Message,
				})
				s.Svc.Hub.BroadcastUI(protocol.TypeUINodeStatus, map[string]any{
					"node_id":        node.ID,
					"update_status":  st.Status,
					"update_message": st.Message,
					"version":        st.Version,
				})
				// Close the old WS session shortly after the node reports "restarting"
				// so legacy node binaries (which blocked in ReadJSON on restart) exit promptly.
				if st.Status == "restarting" {
					go func() {
						time.Sleep(1200 * time.Millisecond)
						peer.Close()
					}()
				}
			}
		}
	}
}

func (s *Server) handleClientWS(c *gin.Context) {
	rawToken := extractBearer(c)
	client, _, err := s.Svc.VerifyClientSession(rawToken)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid or revoked client session"})
		return
	}

	conn, err := wsUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	peer := s.Svc.Hub.RegisterClient(client.ID, c.ClientIP(), conn)
	defer s.Svc.Hub.UnregisterClient(client.ID, peer)

	for {
		_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		var env protocol.Envelope
		if err := conn.ReadJSON(&env); err != nil {
			return
		}
		switch env.Type {
		case protocol.TypeClientHello:
			var p protocol.ClientHelloPayload
			if json.Unmarshal(env.Payload, &p) == nil {
				if p.ProtocolVersion != 0 && p.ProtocolVersion != protocol.ProtocolVersion {
					log.Printf("[master] client #%d hello uses protocol v%d (master v%d); continuing in compatibility mode",
						client.ID, p.ProtocolVersion, protocol.ProtocolVersion)
				}
				now := time.Now()
				s.Svc.Store.DB.Model(&store.Client{}).Where("id = ?", client.ID).Updates(map[string]any{
					"version":      p.Version,
					"os_arch":      p.OSArch,
					"last_ip":      c.ClientIP(),
					"last_seen_at": now,
				})
			}
		case protocol.TypeClientHeartbeat:
			now := time.Now()
			s.Svc.Store.DB.Model(&store.Client{}).Where("id = ?", client.ID).Update("last_seen_at", now)
		case protocol.TypeReqConnectToken:
			var req protocol.ReqConnectTokenReq
			if err := json.Unmarshal(env.Payload, &req); err != nil {
				_ = s.Svc.Hub.ReplyToPeer(peer, env.ReqID, false, "invalid payload", nil)
				continue
			}
			resp, err := s.Svc.IssueConnectToken(client.ID, req.NodeID)
			if err != nil {
				_ = s.Svc.Hub.ReplyToPeer(peer, env.ReqID, false, err.Error(), nil)
				continue
			}
			_ = s.Svc.Hub.ReplyToPeer(peer, env.ReqID, true, "", resp)
		case protocol.TypeTunnelStatusReport:
			var rep protocol.TunnelStatusReportPayload
			if json.Unmarshal(env.Payload, &rep) == nil {
				for _, st := range rep.Statuses {
					s.Svc.Store.DB.Model(&store.Tunnel{}).
						Where("id = ? AND user_id = ?", st.TunnelID, client.UserID).
						Updates(map[string]any{
							"run_status": st.Status,
							"last_error": st.Error,
						})
					s.Svc.Hub.BroadcastUI(protocol.TypeUITunnelStatus, map[string]any{
						"tunnel_id":  st.TunnelID,
						"run_status": st.Status,
						"last_error": st.Error,
					})
				}
			}
		}
	}
}

func (s *Server) handleUIWS(c *gin.Context) {
	token := extractBearer(c)
	claims, err := s.Svc.ParseJWT(token)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	conn, err := wsUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	peer := s.Svc.Hub.RegisterUI(claims.UserID, conn)
	defer s.Svc.Hub.UnregisterUI(peer)

	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
	}
}
