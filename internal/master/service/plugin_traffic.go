package service

import (
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"mofrp/internal/master/store"
	"mofrp/pkg/protocol"
)

// IssueConnectToken issues a 30-second one-time connection token for an online client to connect to a node.
func (s *MasterService) IssueConnectToken(clientID, nodeID uint) (*protocol.ReqConnectTokenResp, error) {
	if !s.Hub.IsClientOnline(clientID) {
		return nil, fmt.Errorf("%w: client control channel is offline", ErrUnauthorized)
	}
	var client store.Client
	if err := s.Store.DB.First(&client, clientID).Error; err != nil {
		return nil, ErrNotFound
	}
	var user store.User
	if err := s.Store.DB.First(&user, client.UserID).Error; err != nil {
		return nil, ErrNotFound
	}
	if user.Status != store.UserStatusActive {
		return nil, fmt.Errorf("%w: account disabled", ErrForbidden)
	}
	if user.TrafficQuotaBytes > 0 && user.TrafficUsedBytes >= user.TrafficQuotaBytes {
		return nil, fmt.Errorf("%w: traffic quota exhausted", ErrQuotaExceeded)
	}

	var node store.Node
	if err := s.Store.DB.First(&node, nodeID).Error; err != nil {
		return nil, ErrNotFound
	}
	if !s.UserCanAccessNode(&user, &node) {
		return nil, fmt.Errorf("%w: node access denied", ErrForbidden)
	}

	tok, exp, err := s.Hub.Tokens.Issue(user.ID, client.ID, node.ID)
	if err != nil {
		return nil, err
	}
	return &protocol.ReqConnectTokenResp{
		NodeID:       node.ID,
		NodeHost:     node.Host,
		NodeBindPort: node.BindPort,
		SharedToken:  node.SharedToken,
		UserKey:      protocol.FormatClientUserKey(client.ID),
		ConnToken:    tok,
		ExpiresAt:    exp.Unix(),
	}, nil
}

// ValidateFrpLogin verifies frps Login plugin callbacks (30s one-time token + live client interlock).
func (s *MasterService) ValidateFrpLogin(req protocol.AuthLoginReq) protocol.AuthLoginResp {
	clientID, ok := protocol.ParseClientUserKey(req.User)
	if !ok {
		return protocol.AuthLoginResp{Allowed: false, Reject: "invalid client identity"}
	}
	if !s.Hub.IsClientOnline(clientID) {
		return protocol.AuthLoginResp{Allowed: false, Reject: "client control session offline"}
	}
	connToken := ""
	if req.Metas != nil {
		connToken = req.Metas["conn_token"]
	}
	if connToken == "" {
		return protocol.AuthLoginResp{Allowed: false, Reject: "missing one-time connect token"}
	}

	claims, err := s.Hub.Tokens.Consume(connToken, clientID, req.NodeID)
	if err != nil {
		s.Store.AddAudit(0, req.User, "security.login_rejected", fmt.Sprintf("node#%d", req.NodeID), err.Error(), "")
		return protocol.AuthLoginResp{Allowed: false, Reject: "connect token rejected: " + err.Error()}
	}

	var user store.User
	if err := s.Store.DB.First(&user, claims.UserID).Error; err != nil || user.Status != store.UserStatusActive {
		return protocol.AuthLoginResp{Allowed: false, Reject: "account unavailable"}
	}
	if user.TrafficQuotaBytes > 0 && user.TrafficUsedBytes >= user.TrafficQuotaBytes {
		return protocol.AuthLoginResp{Allowed: false, Reject: "traffic quota exhausted"}
	}

	s.Hub.RecordFrpSession(clientID, req.NodeID, req.RunID)
	return protocol.AuthLoginResp{
		Allowed:  true,
		ClientID: clientID,
		UserID:   user.ID,
	}
}

// ValidateFrpNewProxy strictly verifies tunnel config against SQLite and enforces server-side bandwidth limits.
func (s *MasterService) ValidateFrpNewProxy(req protocol.AuthNewProxyReq) protocol.AuthNewProxyResp {
	clientID, ok := protocol.ParseClientUserKey(req.User)
	if !ok {
		return protocol.AuthNewProxyResp{Allowed: false, Reject: "invalid client identity"}
	}
	if !s.Hub.IsFrpSessionActive(clientID, req.NodeID, req.RunID) {
		return protocol.AuthNewProxyResp{Allowed: false, Reject: "frp session inactive or grace expired"}
	}

	// Custom domains are explicitly disabled per design spec
	if len(req.CustomDomains) > 0 {
		s.Store.AddAudit(0, req.User, "security.proxy_rejected", req.ProxyName, "custom domains forbidden", "")
		return protocol.AuthNewProxyResp{Allowed: false, Reject: "custom domains are not permitted"}
	}

	var client store.Client
	if err := s.Store.DB.First(&client, clientID).Error; err != nil {
		return protocol.AuthNewProxyResp{Allowed: false, Reject: "client not found"}
	}

	baseName := protocol.StripUserPrefix(req.ProxyName)
	var tunnel store.Tunnel
	if err := s.Store.DB.Where("proxy_name = ? AND user_id = ? AND node_id = ?", baseName, client.UserID, req.NodeID).
		First(&tunnel).Error; err != nil {
		s.Store.AddAudit(client.UserID, req.User, "security.proxy_rejected", req.ProxyName, "tunnel not registered for account/node", "")
		return protocol.AuthNewProxyResp{Allowed: false, Reject: "unauthorized or unknown tunnel"}
	}
	if !tunnel.Enabled {
		return protocol.AuthNewProxyResp{Allowed: false, Reject: "tunnel is disabled"}
	}
	protoMatch := strings.EqualFold(tunnel.Protocol, req.ProxyType)
	if !protoMatch && strings.EqualFold(tunnel.Protocol, "https") && strings.EqualFold(req.ProxyType, "http") {
		var node store.Node
		if err := s.Store.DB.Select("id", "auto_https").First(&node, req.NodeID).Error; err == nil && node.AutoHTTPS {
			protoMatch = true
		}
	}
	if !protoMatch {
		return protocol.AuthNewProxyResp{Allowed: false, Reject: "protocol mismatch"}
	}

	// Strict port / wildcard subdomain match
	if tunnel.Protocol == "tcp" || tunnel.Protocol == "udp" {
		if req.RemotePort != tunnel.RemotePort {
			s.Store.AddAudit(tunnel.UserID, req.User, "security.proxy_rejected", req.ProxyName,
				fmt.Sprintf("port tampering: got %d want %d", req.RemotePort, tunnel.RemotePort), "")
			return protocol.AuthNewProxyResp{Allowed: false, Reject: "remote port mismatch"}
		}
	} else {
		if !strings.EqualFold(req.SubDomain, tunnel.SubDomain) {
			s.Store.AddAudit(tunnel.UserID, req.User, "security.proxy_rejected", req.ProxyName,
				fmt.Sprintf("subdomain tampering: got %q want %q", req.SubDomain, tunnel.SubDomain), "")
			return protocol.AuthNewProxyResp{Allowed: false, Reject: "subdomain mismatch"}
		}
	}

	var user store.User
	if err := s.Store.DB.First(&user, tunnel.UserID).Error; err != nil || user.Status != store.UserStatusActive {
		return protocol.AuthNewProxyResp{Allowed: false, Reject: "user account disabled"}
	}
	if user.TrafficQuotaBytes > 0 && user.TrafficUsedBytes >= user.TrafficQuotaBytes {
		return protocol.AuthNewProxyResp{Allowed: false, Reject: "traffic quota exhausted"}
	}

	// Update tunnel running status
	s.Store.DB.Model(&tunnel).Updates(map[string]any{
		"run_status": store.TunnelRunRunning,
		"last_error": "",
	})
	s.Hub.BroadcastUI(protocol.TypeUITunnelStatus, map[string]any{
		"tunnel_id":  tunnel.ID,
		"run_status": store.TunnelRunRunning,
	})

	bwMbps := effectiveBandwidthMbps(&user, &tunnel)
	return protocol.AuthNewProxyResp{
		Allowed:            true,
		TunnelID:           tunnel.ID,
		BandwidthLimit:     protocol.MbpsToFrpBandwidth(bwMbps),
		BandwidthLimitMode: "server",
	}
}

// ValidateFrpKeepAlive validates Ping and NewWorkConn callbacks against active/grace client sessions and quotas.
func (s *MasterService) ValidateFrpKeepAlive(nodeID uint, userKey, runID string) protocol.AuthPingResp {
	clientID, ok := protocol.ParseClientUserKey(userKey)
	if !ok {
		return protocol.AuthPingResp{Allowed: false, Reject: "invalid user key"}
	}
	if !s.Hub.IsFrpSessionActive(clientID, nodeID, runID) {
		return protocol.AuthPingResp{Allowed: false, Reject: "client control session offline"}
	}
	var client store.Client
	if err := s.Store.DB.First(&client, clientID).Error; err != nil {
		return protocol.AuthPingResp{Allowed: false, Reject: "client not found"}
	}
	var user store.User
	if err := s.Store.DB.First(&user, client.UserID).Error; err != nil || user.Status != store.UserStatusActive {
		return protocol.AuthPingResp{Allowed: false, Reject: "account disabled"}
	}
	if user.TrafficQuotaBytes > 0 && user.TrafficUsedBytes >= user.TrafficQuotaBytes {
		return protocol.AuthPingResp{Allowed: false, Reject: "traffic quota exhausted"}
	}
	return protocol.AuthPingResp{Allowed: true}
}

func (s *MasterService) HandleCloseProxy(ev protocol.EventCloseProxyPayload) {
	baseName := protocol.StripUserPrefix(ev.ProxyName)
	var tunnel store.Tunnel
	if err := s.Store.DB.Where("proxy_name = ? AND node_id = ?", baseName, ev.NodeID).First(&tunnel).Error; err != nil {
		return
	}
	s.Store.DB.Model(&tunnel).Updates(map[string]any{
		"run_status": store.TunnelRunStopped,
		"cur_conns":  0,
	})
	s.Hub.BroadcastUI(protocol.TypeUITunnelStatus, map[string]any{
		"tunnel_id":  tunnel.ID,
		"run_status": store.TunnelRunStopped,
	})
}

// HandleTrafficReport ingests incremental proxy traffic from a Node and enforces automatic quota cutoff.
func (s *MasterService) HandleTrafficReport(rep protocol.TrafficReportPayload) {
	now := time.Now()
	bucket := now.Truncate(time.Hour)

	var totalConns int
	activeProxies := 0
	affectedUsers := make(map[uint]bool)

	for _, p := range rep.Proxies {
		activeProxies++
		totalConns += int(p.CurConns)
		baseName := protocol.StripUserPrefix(p.ProxyName)

		var tunnel store.Tunnel
		if err := s.Store.DB.Where("proxy_name = ? AND node_id = ?", baseName, rep.NodeID).First(&tunnel).Error; err != nil {
			continue
		}

		deltaTotal := p.BytesIn + p.BytesOut
		s.Store.DB.Model(&tunnel).Updates(map[string]any{
			"cur_conns":         p.CurConns,
			"traffic_in_bytes":  gorm.Expr("traffic_in_bytes + ?", p.BytesIn),
			"traffic_out_bytes": gorm.Expr("traffic_out_bytes + ?", p.BytesOut),
		})

		if deltaTotal > 0 {
			affectedUsers[tunnel.UserID] = true
			s.Store.DB.Model(&store.User{}).Where("id = ?", tunnel.UserID).
				Update("traffic_used_bytes", gorm.Expr("traffic_used_bytes + ?", deltaTotal))

			// Upsert TrafficHourly bucket
			_ = s.Store.DB.Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "bucket_hour"}, {Name: "tunnel_id"}},
				DoUpdates: clause.Assignments(map[string]any{
					"bytes_in":  gorm.Expr("bytes_in + ?", p.BytesIn),
					"bytes_out": gorm.Expr("bytes_out + ?", p.BytesOut),
				}),
			}).Create(&store.TrafficHourly{
				BucketHour: bucket,
				UserID:     tunnel.UserID,
				NodeID:     rep.NodeID,
				TunnelID:   tunnel.ID,
				BytesIn:    p.BytesIn,
				BytesOut:   p.BytesOut,
			}).Error
		}
	}

	s.Store.DB.Model(&store.Node{}).Where("id = ?", rep.NodeID).Updates(map[string]any{
		"active_conns":   totalConns,
		"active_proxies": activeProxies,
		"last_seen_at":   now,
	})

	// Check quota cutoff for affected users
	for uid := range affectedUsers {
		var user store.User
		if err := s.Store.DB.First(&user, uid).Error; err != nil {
			continue
		}
		if user.TrafficQuotaBytes > 0 && user.TrafficUsedBytes >= user.TrafficQuotaBytes {
			s.cutoffUserTraffic(&user)
		}
	}

	if len(rep.Proxies) > 0 {
		s.Hub.BroadcastUI(protocol.TypeUITrafficTick, map[string]any{
			"node_id":        rep.NodeID,
			"active_conns":   totalConns,
			"active_proxies": activeProxies,
		})
	}
}

func (s *MasterService) cutoffUserTraffic(user *store.User) {
	var clients []store.Client
	s.Store.DB.Where("user_id = ?", user.ID).Find(&clients)
	for _, c := range clients {
		s.Hub.KickClientImmediately(c.ID, "traffic quota exhausted", false)
	}
	s.Store.AddAudit(user.ID, user.Username, "quota.cutoff", user.Username,
		fmt.Sprintf("used=%d quota=%d", user.TrafficUsedBytes, user.TrafficQuotaBytes), "")
}
