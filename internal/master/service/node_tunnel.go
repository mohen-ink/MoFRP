package service

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/fatedier/frp/pkg/config/types"

	"mofrp/internal/master/store"
	"mofrp/pkg/crypto"
	"mofrp/pkg/protocol"
)

var subdomainRegex = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$`)

var supportedProtocols = map[string]bool{
	"tcp":   true,
	"udp":   true,
	"http":  true,
	"https": true,
}

// --- Node Management ---

type NodeInput struct {
	Name           string `json:"name"`
	Host           string `json:"host"`
	BindPort       int    `json:"bind_port"`
	VhostHTTPPort  int    `json:"vhost_http_port"`
	VhostHTTPSPort int    `json:"vhost_https_port"`
	SubDomainHost  string `json:"subdomain_host"`
	AutoHTTPS      *bool  `json:"auto_https"`
	AllowPorts     string `json:"allow_ports"`
	AllowProtocols string `json:"allow_protocols"`
	IsPublic       *bool  `json:"is_public"`
	Description    string `json:"description"`
}

func (s *MasterService) CreateNode(actorID uint, actorName string, in NodeInput, ip string) (*store.Node, string, error) {
	if strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.Host) == "" {
		return nil, "", fmt.Errorf("%w: name and host are required", ErrBadRequest)
	}
	if in.BindPort <= 0 {
		in.BindPort = 7000
	}
	if in.AllowPorts == "" {
		in.AllowPorts = "10000-20000"
	}
	if _, err := types.NewPortsRangeSliceFromString(in.AllowPorts); err != nil {
		return nil, "", fmt.Errorf("%w: invalid allow_ports format: %v", ErrBadRequest, err)
	}
	if in.AllowProtocols == "" {
		in.AllowProtocols = "tcp,udp,http,https"
	}
	isPublic := true
	if in.IsPublic != nil {
		isPublic = *in.IsPublic
	}

	plainSecret, err := crypto.RandomHex(24)
	if err != nil {
		return nil, "", err
	}
	sharedToken, err := crypto.RandomHex(24)
	if err != nil {
		return nil, "", err
	}

	autoHTTPS := false
	if in.AutoHTTPS != nil {
		autoHTTPS = *in.AutoHTTPS
	}

	node := store.Node{
		Name:           strings.TrimSpace(in.Name),
		Host:           strings.TrimSpace(in.Host),
		BindPort:       in.BindPort,
		VhostHTTPPort:  in.VhostHTTPPort,
		VhostHTTPSPort: in.VhostHTTPSPort,
		SubDomainHost:  strings.ToLower(strings.TrimSpace(in.SubDomainHost)),
		AutoHTTPS:      autoHTTPS,
		AllowPorts:     strings.TrimSpace(in.AllowPorts),
		AllowProtocols: normalizeProtocols(in.AllowProtocols),
		SecretHash:     crypto.SHA256Hex(plainSecret),
		SharedToken:    sharedToken,
		IsPublic:       isPublic,
		Description:    strings.TrimSpace(in.Description),
		Status:         store.NodeStatusOffline,
	}
	if err := s.Store.DB.Create(&node).Error; err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrConflict, err)
	}
	s.Store.AddAudit(actorID, actorName, "node.create", node.Name, fmt.Sprintf("host=%s bind=%d", node.Host, node.BindPort), ip)
	return &node, plainSecret, nil
}

func (s *MasterService) UpdateNode(actorID uint, actorName string, nodeID uint, in NodeInput, ip string) (*store.Node, error) {
	var node store.Node
	if err := s.Store.DB.First(&node, nodeID).Error; err != nil {
		return nil, ErrNotFound
	}
	if strings.TrimSpace(in.Name) != "" {
		node.Name = strings.TrimSpace(in.Name)
	}
	if strings.TrimSpace(in.Host) != "" {
		node.Host = strings.TrimSpace(in.Host)
	}
	if in.BindPort > 0 {
		node.BindPort = in.BindPort
	}
	node.VhostHTTPPort = in.VhostHTTPPort
	node.VhostHTTPSPort = in.VhostHTTPSPort
	node.SubDomainHost = strings.ToLower(strings.TrimSpace(in.SubDomainHost))
	if in.AutoHTTPS != nil {
		node.AutoHTTPS = *in.AutoHTTPS
	}
	if strings.TrimSpace(in.AllowPorts) != "" {
		if _, err := types.NewPortsRangeSliceFromString(in.AllowPorts); err != nil {
			return nil, fmt.Errorf("%w: invalid allow_ports: %v", ErrBadRequest, err)
		}
		node.AllowPorts = strings.TrimSpace(in.AllowPorts)
	}
	if strings.TrimSpace(in.AllowProtocols) != "" {
		node.AllowProtocols = normalizeProtocols(in.AllowProtocols)
	}
	if in.IsPublic != nil {
		node.IsPublic = *in.IsPublic
	}
	node.Description = strings.TrimSpace(in.Description)

	if err := s.Store.DB.Save(&node).Error; err != nil {
		return nil, err
	}
	_ = s.PushNodeConfig(node.ID)
	_ = s.PushNodeHTTPSHosts(node.ID)
	s.resyncClientsForNode(node.ID)
	s.Store.AddAudit(actorID, actorName, "node.update", node.Name, fmt.Sprintf("bind=%d allow=%s", node.BindPort, node.AllowPorts), ip)
	return &node, nil
}

func (s *MasterService) ResetNodeSecret(actorID uint, actorName string, nodeID uint, ip string) (string, error) {
	var node store.Node
	if err := s.Store.DB.First(&node, nodeID).Error; err != nil {
		return "", ErrNotFound
	}
	plainSecret, err := crypto.RandomHex(24)
	if err != nil {
		return "", err
	}
	if err := s.Store.DB.Model(&node).Update("secret_hash", crypto.SHA256Hex(plainSecret)).Error; err != nil {
		return "", err
	}
	s.Store.AddAudit(actorID, actorName, "node.reset_secret", node.Name, "node secret rotated", ip)
	return plainSecret, nil
}

func (s *MasterService) PushNodeConfig(nodeID uint) error {
	var node store.Node
	if err := s.Store.DB.First(&node, nodeID).Error; err != nil {
		return err
	}
	payload := protocol.NodeConfigPayload{
		ConfigHash:     computeNodeConfigHash(&node),
		NodeID:         node.ID,
		Name:           node.Name,
		Host:           node.Host,
		BindPort:       node.BindPort,
		VhostHTTPPort:  node.VhostHTTPPort,
		VhostHTTPSPort: node.VhostHTTPSPort,
		SubDomainHost:  node.SubDomainHost,
		AllowPorts:     node.AllowPorts,
		AllowProtocols: node.AllowProtocols,
		SharedToken:    node.SharedToken,
		AutoHTTPS:      node.AutoHTTPS,
	}
	if node.AutoHTTPS {
		var cert store.Certificate
		if err := s.Store.DB.Where("node_id = ? AND status = ?", node.ID, store.CertStatusValid).First(&cert).Error; err == nil && cert.CertPEM != "" && cert.KeyPEMEnc != "" {
			if keyPEM, err := crypto.DecryptString(s.EncKey, cert.KeyPEMEnc); err == nil && keyPEM != "" {
				payload.TLSCertPEM = cert.CertPEM
				payload.TLSKeyPEM = keyPEM
				payload.CertFingerprint = cert.Fingerprint
			}
		}
	}
	return s.Hub.SendToNode(node.ID, protocol.TypeNodeConfigPush, payload)
}

// PushNodeHTTPSHosts pushes the list of active HTTPS tunnel hostnames on nodeID
// so the node HTTP front proxy can redirect http:// -> https:// requests immediately.
func (s *MasterService) PushNodeHTTPSHosts(nodeID uint) error {
	if !s.Hub.IsNodeOnline(nodeID) {
		return nil
	}
	var node store.Node
	if err := s.Store.DB.First(&node, nodeID).Error; err != nil {
		return err
	}
	hosts := make([]string, 0)
	if strings.TrimSpace(node.SubDomainHost) != "" {
		var subs []string
		s.Store.DB.Model(&store.Tunnel{}).
			Where("node_id = ? AND protocol = ? AND enabled = ? AND sub_domain != ''", node.ID, "https", true).
			Pluck("sub_domain", &subs)
		root := strings.ToLower(strings.TrimSpace(node.SubDomainHost))
		for _, sub := range subs {
			sub = strings.ToLower(strings.TrimSpace(sub))
			if sub != "" {
				hosts = append(hosts, sub+"."+root)
			}
		}
	}
	return s.Hub.SendToNode(node.ID, protocol.TypeNodeHTTPSHosts, protocol.NodeHTTPSHostsPayload{
		VhostHTTPSPort: node.VhostHTTPSPort,
		Hosts:          hosts,
	})
}

func (s *MasterService) UserCanAccessNode(user *store.User, node *store.Node) bool {
	if user.Role == store.RoleAdmin || node.IsPublic {
		return true
	}
	var cnt int64
	s.Store.DB.Model(&store.UserNodePermission{}).
		Where("user_id = ? AND node_id = ?", user.ID, node.ID).Count(&cnt)
	return cnt > 0
}

func (s *MasterService) ListAccessibleNodes(user *store.User) ([]store.Node, error) {
	var nodes []store.Node
	if user.Role == store.RoleAdmin {
		if err := s.Store.DB.Order("id asc").Find(&nodes).Error; err != nil {
			return nil, err
		}
		return nodes, nil
	}
	var permittedIDs []uint
	s.Store.DB.Model(&store.UserNodePermission{}).Where("user_id = ?", user.ID).Pluck("node_id", &permittedIDs)
	q := s.Store.DB.Order("id asc")
	if len(permittedIDs) > 0 {
		q = q.Where("is_public = ? OR id IN ?", true, permittedIDs)
	} else {
		q = q.Where("is_public = ?", true)
	}
	if err := q.Find(&nodes).Error; err != nil {
		return nil, err
	}
	return nodes, nil
}

// --- Tunnel Management ---

type TunnelInput struct {
	UserID             uint   `json:"user_id,omitempty"`
	ClientID           uint   `json:"client_id,omitempty"` // ignored: tunnels are account-scoped
	NodeID             uint   `json:"node_id"`
	Name               string `json:"name"`
	Protocol           string `json:"protocol"`
	LocalIP            string `json:"local_ip"`
	LocalPort          int    `json:"local_port"`
	RemotePort         int    `json:"remote_port"` // 0 for auto-alloc on TCP/UDP
	SubDomain          string `json:"subdomain"`
	BandwidthLimitMbps int    `json:"bandwidth_limit_mbps"`
	Enabled            *bool  `json:"enabled"`
}

func (s *MasterService) CreateTunnel(actor *store.User, in TunnelInput, ip string) (*store.Tunnel, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Protocol = strings.ToLower(strings.TrimSpace(in.Protocol))
	in.LocalIP = strings.TrimSpace(in.LocalIP)
	in.SubDomain = strings.ToLower(strings.TrimSpace(in.SubDomain))
	if in.LocalIP == "" {
		in.LocalIP = "127.0.0.1"
	}
	if in.Name == "" {
		return nil, fmt.Errorf("%w: tunnel name required", ErrBadRequest)
	}
	if !supportedProtocols[in.Protocol] {
		return nil, fmt.Errorf("%w: unsupported protocol %q (supported: tcp, udp, http, https)", ErrBadRequest, in.Protocol)
	}
	if in.LocalPort < 1 || in.LocalPort > 65535 {
		return nil, fmt.Errorf("%w: local_port must be 1-65535", ErrBadRequest)
	}

	// Determine account owner (tunnels are account-scoped and do not require a bound client)
	ownerID := actor.ID
	if actor.Role == store.RoleAdmin && in.UserID > 0 {
		ownerID = in.UserID
	}
	var owner store.User
	if err := s.Store.DB.First(&owner, ownerID).Error; err != nil {
		return nil, ErrNotFound
	}
	if owner.MaxTunnels > 0 {
		var count int64
		s.Store.DB.Model(&store.Tunnel{}).Where("user_id = ?", owner.ID).Count(&count)
		if int(count) >= owner.MaxTunnels {
			return nil, fmt.Errorf("%w: max tunnels limit (%d) reached", ErrQuotaExceeded, owner.MaxTunnels)
		}
	}

	// Verify node & protocol permissions
	var node store.Node
	if err := s.Store.DB.First(&node, in.NodeID).Error; err != nil {
		return nil, fmt.Errorf("%w: node not found", ErrNotFound)
	}
	if !s.UserCanAccessNode(&owner, &node) {
		return nil, fmt.Errorf("%w: no access to selected node", ErrForbidden)
	}
	if !nodeAllowsProtocol(&node, in.Protocol) {
		return nil, fmt.Errorf("%w: node %q does not allow protocol %s", ErrBadRequest, node.Name, in.Protocol)
	}
	if err := validateNodeWebPorts(&node, in.Protocol); err != nil {
		return nil, err
	}

	// Validate remote_port or wildcard subdomain
	if in.Protocol == "tcp" || in.Protocol == "udp" {
		in.SubDomain = ""
		port, err := s.validateOrAllocatePort(&node, in.RemotePort, 0)
		if err != nil {
			return nil, err
		}
		in.RemotePort = port
	} else {
		in.RemotePort = 0
		if err := s.validateSubdomain(&node, in.SubDomain, 0); err != nil {
			return nil, err
		}
	}

	// Clamp bandwidth limit to user quota if set
	bw := in.BandwidthLimitMbps
	if bw < 0 {
		bw = 0
	}
	if owner.MaxBandwidthMbps > 0 && (bw == 0 || bw > owner.MaxBandwidthMbps) {
		bw = owner.MaxBandwidthMbps
	}

	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}

	tunnel := store.Tunnel{
		UserID:             owner.ID,
		ClientID:           0,
		NodeID:             node.ID,
		Name:               in.Name,
		ProxyName:          "tmp_" + mustRandHex(8),
		Protocol:           in.Protocol,
		LocalIP:            in.LocalIP,
		LocalPort:          in.LocalPort,
		RemotePort:         in.RemotePort,
		SubDomain:          in.SubDomain,
		BandwidthLimitMbps: bw,
		Enabled:            enabled,
		RunStatus:          store.TunnelRunStopped,
	}
	if err := s.Store.DB.Create(&tunnel).Error; err != nil {
		return nil, err
	}
	tunnel.ProxyName = protocol.FormatTunnelProxyName(tunnel.ID)
	if err := s.Store.DB.Model(&tunnel).Update("proxy_name", tunnel.ProxyName).Error; err != nil {
		return nil, err
	}

	s.SyncUserTunnels(owner.ID)
	_ = s.PushNodeHTTPSHosts(tunnel.NodeID)
	s.Store.AddAudit(actor.ID, actor.Username, "tunnel.create", tunnel.ProxyName,
		fmt.Sprintf("%s %s:%d -> node#%d port=%d sub=%s", tunnel.Protocol, tunnel.LocalIP, tunnel.LocalPort, tunnel.NodeID, tunnel.RemotePort, tunnel.SubDomain), ip)
	return &tunnel, nil
}

func (s *MasterService) UpdateTunnel(actor *store.User, tunnelID uint, in TunnelInput, ip string) (*store.Tunnel, error) {
	var tunnel store.Tunnel
	if err := s.Store.DB.First(&tunnel, tunnelID).Error; err != nil {
		return nil, ErrNotFound
	}
	if actor.Role != store.RoleAdmin && tunnel.UserID != actor.ID {
		return nil, ErrForbidden
	}

	oldNodeID := tunnel.NodeID
	oldProto := tunnel.Protocol
	oldRemotePort := tunnel.RemotePort
	oldSubDomain := tunnel.SubDomain

	if strings.TrimSpace(in.Name) != "" {
		tunnel.Name = strings.TrimSpace(in.Name)
	}
	if strings.TrimSpace(in.LocalIP) != "" {
		tunnel.LocalIP = strings.TrimSpace(in.LocalIP)
	}
	if in.LocalPort >= 1 && in.LocalPort <= 65535 {
		tunnel.LocalPort = in.LocalPort
	}
	if in.Protocol != "" {
		p := strings.ToLower(strings.TrimSpace(in.Protocol))
		if !supportedProtocols[p] {
			return nil, fmt.Errorf("%w: unsupported protocol", ErrBadRequest)
		}
		tunnel.Protocol = p
	}
	if in.NodeID > 0 {
		tunnel.NodeID = in.NodeID
	}
	tunnel.ClientID = 0

	var owner store.User
	if err := s.Store.DB.First(&owner, tunnel.UserID).Error; err != nil {
		return nil, ErrNotFound
	}
	var node store.Node
	if err := s.Store.DB.First(&node, tunnel.NodeID).Error; err != nil {
		return nil, fmt.Errorf("%w: node not found", ErrNotFound)
	}
	if !s.UserCanAccessNode(&owner, &node) {
		return nil, fmt.Errorf("%w: no access to selected node", ErrForbidden)
	}
	if !nodeAllowsProtocol(&node, tunnel.Protocol) {
		return nil, fmt.Errorf("%w: node does not allow protocol %s", ErrBadRequest, tunnel.Protocol)
	}
	if err := validateNodeWebPorts(&node, tunnel.Protocol); err != nil {
		return nil, err
	}

	if tunnel.Protocol == "tcp" || tunnel.Protocol == "udp" {
		targetPort := in.RemotePort
		if targetPort == 0 {
			targetPort = tunnel.RemotePort
		}
		port, err := s.validateOrAllocatePort(&node, targetPort, tunnel.ID)
		if err != nil {
			return nil, err
		}
		tunnel.RemotePort = port
		tunnel.SubDomain = ""
	} else {
		sub := strings.ToLower(strings.TrimSpace(in.SubDomain))
		if sub == "" {
			sub = tunnel.SubDomain
		}
		if err := s.validateSubdomain(&node, sub, tunnel.ID); err != nil {
			return nil, err
		}
		tunnel.SubDomain = sub
		tunnel.RemotePort = 0
	}

	if in.BandwidthLimitMbps >= 0 {
		bw := in.BandwidthLimitMbps
		if owner.MaxBandwidthMbps > 0 && (bw == 0 || bw > owner.MaxBandwidthMbps) {
			bw = owner.MaxBandwidthMbps
		}
		tunnel.BandwidthLimitMbps = bw
	}
	if in.Enabled != nil {
		tunnel.Enabled = *in.Enabled
	}

	if err := s.Store.DB.Save(&tunnel).Error; err != nil {
		return nil, err
	}

	if !tunnel.Enabled || oldNodeID != tunnel.NodeID || oldProto != tunnel.Protocol || oldRemotePort != tunnel.RemotePort || oldSubDomain != tunnel.SubDomain {
		s.kickUserTunnelProxy(tunnel.UserID, oldNodeID, tunnel.ProxyName, "tunnel updated or disabled")
	}
	s.SyncUserTunnels(tunnel.UserID)
	if oldNodeID != tunnel.NodeID {
		_ = s.PushNodeHTTPSHosts(oldNodeID)
	}
	_ = s.PushNodeHTTPSHosts(tunnel.NodeID)
	s.Store.AddAudit(actor.ID, actor.Username, "tunnel.update", tunnel.ProxyName,
		fmt.Sprintf("enabled=%v node#%d port=%d sub=%s", tunnel.Enabled, tunnel.NodeID, tunnel.RemotePort, tunnel.SubDomain), ip)
	return &tunnel, nil
}

func (s *MasterService) DeleteTunnel(actor *store.User, tunnelID uint, ip string) error {
	var tunnel store.Tunnel
	if err := s.Store.DB.First(&tunnel, tunnelID).Error; err != nil {
		return ErrNotFound
	}
	if actor.Role != store.RoleAdmin && tunnel.UserID != actor.ID {
		return ErrForbidden
	}
	if err := s.Store.DB.Delete(&tunnel).Error; err != nil {
		return err
	}
	s.kickUserTunnelProxy(tunnel.UserID, tunnel.NodeID, tunnel.ProxyName, "tunnel deleted")
	s.SyncUserTunnels(tunnel.UserID)
	_ = s.PushNodeHTTPSHosts(tunnel.NodeID)
	s.Store.AddAudit(actor.ID, actor.Username, "tunnel.delete", tunnel.ProxyName, tunnel.Name, ip)
	return nil
}

func (s *MasterService) kickUserTunnelProxy(userID, nodeID uint, proxyName, reason string) {
	var clients []store.Client
	s.Store.DB.Where("user_id = ?", userID).Find(&clients)
	for _, cl := range clients {
		s.Hub.KickProxy(nodeID, protocol.FormatClientUserKey(cl.ID)+"."+proxyName, reason)
	}
}

// SyncUserTunnels pushes the account's enabled tunnels to every online client owned by the user.
func (s *MasterService) SyncUserTunnels(userID uint) {
	var clients []store.Client
	s.Store.DB.Where("user_id = ?", userID).Find(&clients)
	for _, cl := range clients {
		if s.Hub.IsClientOnline(cl.ID) {
			_ = s.SyncClientTunnels(cl.ID)
		}
	}
}

// SyncClientTunnels pushes the complete enabled account tunnel list to an online client for in-memory hot reload.
func (s *MasterService) SyncClientTunnels(clientID uint) error {
	if !s.Hub.IsClientOnline(clientID) {
		return nil
	}
	var client store.Client
	if err := s.Store.DB.First(&client, clientID).Error; err != nil {
		return err
	}
	var user store.User
	if err := s.Store.DB.First(&user, client.UserID).Error; err != nil {
		return err
	}

	var tunnels []store.Tunnel
	if user.Status == store.UserStatusActive && (user.TrafficQuotaBytes <= 0 || user.TrafficUsedBytes < user.TrafficQuotaBytes) {
		s.Store.DB.Preload("Node").
			Where("user_id = ? AND enabled = ?", user.ID, true).
			Order("id asc").
			Find(&tunnels)
	}

	specs := make([]protocol.TunnelSpec, 0, len(tunnels))
	for _, t := range tunnels {
		if t.Node == nil || t.Node.Status != store.NodeStatusOnline {
			// Still send specs for offline nodes? Better only active/configured nodes so client shows accurate target
			if t.Node == nil {
				continue
			}
		}
		bw := effectiveBandwidthMbps(&user, &t)
		specs = append(specs, protocol.TunnelSpec{
			ID:                 t.ID,
			Name:               t.Name,
			ProxyName:          t.ProxyName,
			NodeID:             t.NodeID,
			NodeName:           t.Node.Name,
			NodeHost:           t.Node.Host,
			NodeBindPort:       t.Node.BindPort,
			NodeVhostHTTPPort:  t.Node.VhostHTTPPort,
			NodeVhostHTTPSPort: t.Node.VhostHTTPSPort,
			NodeSubDomainHost:  t.Node.SubDomainHost,
			NodeAutoHTTPS:      t.Node.AutoHTTPS,
			Protocol:           t.Protocol,
			LocalIP:            t.LocalIP,
			LocalPort:          t.LocalPort,
			RemotePort:         t.RemotePort,
			SubDomain:          t.SubDomain,
			BandwidthLimitMbps: bw,
			Enabled:            t.Enabled,
		})
	}

	return s.Hub.SendToClient(clientID, protocol.TypeSyncTunnels, protocol.SyncTunnelsPayload{
		Revision: s.Hub.NextRevision(),
		Tunnels:  specs,
	})
}

type TunnelCheckInput struct {
	NodeID     uint
	Protocol   string
	RemotePort int
	SubDomain  string
	ExcludeID  uint
}

type TunnelCheckResult struct {
	Valid         bool   `json:"valid"`
	Message       string `json:"message"`
	Warning       string `json:"warning,omitempty"`
	AllocatedPort int    `json:"allocated_port,omitempty"`
	Endpoint      string `json:"endpoint,omitempty"`
	AutoHTTPS     bool   `json:"auto_https"`
}

// CheckTunnelTarget performs live validation of a tunnel's node, protocol, remote port, or subdomain prefix
// without creating or modifying any database records.
func (s *MasterService) CheckTunnelTarget(actor *store.User, in TunnelCheckInput) (*TunnelCheckResult, error) {
	if in.NodeID == 0 {
		return &TunnelCheckResult{Valid: false, Message: "请选择目标节点"}, nil
	}
	var node store.Node
	if err := s.Store.DB.First(&node, in.NodeID).Error; err != nil {
		return nil, ErrNotFound
	}
	if !s.UserCanAccessNode(actor, &node) {
		return nil, ErrForbidden
	}

	proto := strings.ToLower(strings.TrimSpace(in.Protocol))
	if !supportedProtocols[proto] {
		return &TunnelCheckResult{Valid: false, Message: "不支持的协议类型"}, nil
	}
	if !nodeAllowsProtocol(&node, proto) {
		return &TunnelCheckResult{
			Valid:   false,
			Message: fmt.Sprintf("节点 %q 不允许协议 %s", node.Name, strings.ToUpper(proto)),
		}, nil
	}

	if proto == "tcp" || proto == "udp" {
		if in.RemotePort < 0 || in.RemotePort > 65535 {
			return &TunnelCheckResult{
				Valid:     false,
				Message:   "远程端口必须为 0–65535（0 表示自动分配）",
				AutoHTTPS: node.AutoHTTPS,
			}, nil
		}
		port, err := s.validateOrAllocatePort(&node, in.RemotePort, in.ExcludeID)
		if err != nil {
			return &TunnelCheckResult{
				Valid:     false,
				Message:   stripErrPrefix(err),
				AutoHTTPS: node.AutoHTTPS,
			}, nil
		}
		ep := fmt.Sprintf("%s:%d", node.Host, port)
		msg := fmt.Sprintf("端口 %d 可用 (%s)", port, ep)
		if in.RemotePort == 0 {
			msg = fmt.Sprintf("将自动分配可用端口 %d (%s)", port, ep)
		}
		return &TunnelCheckResult{
			Valid:         true,
			Message:       msg,
			AllocatedPort: port,
			Endpoint:      ep,
			AutoHTTPS:     node.AutoHTTPS,
		}, nil
	}

	if err := validateNodeWebPorts(&node, proto); err != nil {
		return &TunnelCheckResult{
			Valid:     false,
			Message:   stripErrPrefix(err),
			AutoHTTPS: node.AutoHTTPS,
		}, nil
	}
	sub := strings.ToLower(strings.TrimSpace(in.SubDomain))
	if sub == "" {
		return &TunnelCheckResult{
			Valid:     false,
			Message:   "请输入泛子域名前缀",
			AutoHTTPS: node.AutoHTTPS,
		}, nil
	}
	if err := s.validateSubdomain(&node, sub, in.ExcludeID); err != nil {
		return &TunnelCheckResult{
			Valid:     false,
			Message:   stripErrPrefix(err),
			AutoHTTPS: node.AutoHTTPS,
		}, nil
	}

	host := sub + "." + strings.ToLower(strings.TrimSpace(node.SubDomainHost))
	res := &TunnelCheckResult{
		Valid:     true,
		AutoHTTPS: node.AutoHTTPS,
	}
	if proto == "http" {
		portSuffix := ""
		if node.VhostHTTPPort > 0 && node.VhostHTTPPort != 80 {
			portSuffix = fmt.Sprintf(":%d", node.VhostHTTPPort)
		}
		if node.VhostHTTPPort > 0 {
			res.Endpoint = "http://" + host + portSuffix
			res.Message = fmt.Sprintf("前缀 %q 可用：%s", sub, res.Endpoint)
			if node.AutoHTTPS && node.VhostHTTPSPort > 0 {
				res.Message += "（已启用 Auto-HTTPS，亦支持 https 访问）"
			}
		} else {
			httpsSuffix := ""
			if node.VhostHTTPSPort > 0 && node.VhostHTTPSPort != 443 {
				httpsSuffix = fmt.Sprintf(":%d", node.VhostHTTPSPort)
			}
			res.Endpoint = "https://" + host + httpsSuffix
			res.Message = fmt.Sprintf("前缀 %q 可用：%s", sub, res.Endpoint)
		}
	} else {
		portSuffix := ""
		if node.VhostHTTPSPort > 0 && node.VhostHTTPSPort != 443 {
			portSuffix = fmt.Sprintf(":%d", node.VhostHTTPSPort)
		}
		res.Endpoint = "https://" + host + portSuffix
		if node.AutoHTTPS {
			res.Message = fmt.Sprintf("前缀 %q 可用：%s（由节点 Auto-HTTPS 终结 TLS，HTTP 自动重定向至 HTTPS）", sub, res.Endpoint)
		} else {
			res.Message = fmt.Sprintf("前缀 %q 可用：%s（HTTP 将重定向至 HTTPS）", sub, res.Endpoint)
			res.Warning = "该节点未启用 Auto-HTTPS 泛域名证书，将采用 TLS SNI 透传——要求本地目标端口自身支持 HTTPS，否则浏览器访问将报错 ERR_SSL_PROTOCOL_ERROR；普通 HTTP 服务请先在「泛域名证书」配置证书或改用 HTTP。"
		}
	}
	return res, nil
}

func validateNodeWebPorts(node *store.Node, proto string) error {
	if proto == "https" && node.VhostHTTPSPort <= 0 {
		return fmt.Errorf("%w: 节点 %q 未开启 HTTPS 端口 (vhost_https_port=0)", ErrBadRequest, node.Name)
	}
	if proto == "http" && node.VhostHTTPPort <= 0 && !node.AutoHTTPS {
		return fmt.Errorf("%w: 节点 %q 未开启 HTTP 端口 (vhost_http_port=0)", ErrBadRequest, node.Name)
	}
	return nil
}

func stripErrPrefix(err error) string {
	s := err.Error()
	for _, prefix := range []string{ErrBadRequest.Error() + ": ", ErrConflict.Error() + ": "} {
		if strings.HasPrefix(s, prefix) {
			return strings.TrimPrefix(s, prefix)
		}
	}
	return s
}

func (s *MasterService) validateOrAllocatePort(node *store.Node, desired int, excludeTunnelID uint) (int, error) {
	ranges, err := types.NewPortsRangeSliceFromString(node.AllowPorts)
	if err != nil || len(ranges) == 0 {
		return 0, fmt.Errorf("%w: node allow_ports is invalid", ErrBadRequest)
	}

	var usedPorts []int
	q := s.Store.DB.Model(&store.Tunnel{}).Where("node_id = ? AND remote_port > 0", node.ID)
	if excludeTunnelID > 0 {
		q = q.Where("id != ?", excludeTunnelID)
	}
	q.Pluck("remote_port", &usedPorts)
	usedSet := make(map[int]bool, len(usedPorts))
	for _, p := range usedPorts {
		usedSet[p] = true
	}

	if desired > 0 {
		if !portInRanges(desired, ranges) {
			return 0, fmt.Errorf("%w: 端口 %d 不在节点允许范围 (%s) 内", ErrBadRequest, desired, node.AllowPorts)
		}
		if usedSet[desired] {
			return 0, fmt.Errorf("%w: 端口 %d 在节点 %q 上已被占用", ErrConflict, desired, node.Name)
		}
		return desired, nil
	}

	// Auto-allocate first free port in allowed ranges
	for _, r := range ranges {
		if r.Single > 0 {
			if !usedSet[r.Single] {
				return r.Single, nil
			}
			continue
		}
		for p := r.Start; p <= r.End; p++ {
			if !usedSet[p] {
				return p, nil
			}
		}
	}
	return 0, fmt.Errorf("%w: 节点 %q 允许端口段已无可用端口", ErrConflict, node.Name)
}

func (s *MasterService) validateSubdomain(node *store.Node, sub string, excludeTunnelID uint) error {
	if node.SubDomainHost == "" {
		return fmt.Errorf("%w: 节点 %q 尚未配置泛解析根域名", ErrBadRequest, node.Name)
	}
	if !subdomainRegex.MatchString(sub) {
		return fmt.Errorf("%w: 域名前缀须为 1-32 位小写字母、数字或连字符（不能以连字符开头或结尾）", ErrBadRequest)
	}
	settings, err := s.Store.GetSettings()
	if err == nil && settings.ReservedSubdomains != "" {
		for _, r := range strings.Split(settings.ReservedSubdomains, ",") {
			if strings.EqualFold(strings.TrimSpace(r), sub) {
				return fmt.Errorf("%w: 域名前缀 %q 为系统保留词", ErrBadRequest, sub)
			}
		}
	}
	var cnt int64
	q := s.Store.DB.Model(&store.Tunnel{}).Where("node_id = ? AND LOWER(sub_domain) = ?", node.ID, strings.ToLower(sub))
	if excludeTunnelID > 0 {
		q = q.Where("id != ?", excludeTunnelID)
	}
	if err := q.Count(&cnt).Error; err != nil {
		return err
	}
	if cnt > 0 {
		return fmt.Errorf("%w: 域名前缀 %q 在节点 %q 上已被占用（HTTP/HTTPS 共用前缀，仅允许出现一次）", ErrConflict, sub, node.Name)
	}
	return nil
}

func portInRanges(port int, ranges []types.PortsRange) bool {
	for _, r := range ranges {
		if r.Single > 0 && r.Single == port {
			return true
		}
		if r.Start > 0 && port >= r.Start && port <= r.End {
			return true
		}
	}
	return false
}

func nodeAllowsProtocol(node *store.Node, proto string) bool {
	for _, p := range strings.Split(node.AllowProtocols, ",") {
		if strings.EqualFold(strings.TrimSpace(p), proto) {
			return true
		}
	}
	return false
}

func normalizeProtocols(raw string) string {
	var out []string
	seen := make(map[string]bool)
	for _, part := range strings.Split(raw, ",") {
		p := strings.ToLower(strings.TrimSpace(part))
		if supportedProtocols[p] && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return "tcp,udp,http,https"
	}
	return strings.Join(out, ",")
}

func effectiveBandwidthMbps(user *store.User, tunnel *store.Tunnel) int {
	if user.MaxBandwidthMbps > 0 && tunnel.BandwidthLimitMbps > 0 {
		if tunnel.BandwidthLimitMbps < user.MaxBandwidthMbps {
			return tunnel.BandwidthLimitMbps
		}
		return user.MaxBandwidthMbps
	}
	if tunnel.BandwidthLimitMbps > 0 {
		return tunnel.BandwidthLimitMbps
	}
	return user.MaxBandwidthMbps
}

func mustRandHex(n int) string {
	s, err := crypto.RandomHex(n)
	if err != nil {
		return strconv.FormatInt(123456, 10)
	}
	return s
}
