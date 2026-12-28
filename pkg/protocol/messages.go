package protocol

import (
	"encoding/json"
	"time"
)

// ProtocolVersion identifies the wire format of the WebSocket control channel.
// It is bumped when an incompatible message change ships. Master accepts older
// peers (no hard rejection) and logs a warning so mixed-version rollouts stay
// possible.
const ProtocolVersion = 1

// Envelope is the unified JSON message format used over WebSocket (Master <-> Node/Client/UI)
// and authenticated local IPC (Desktop <-> Sidecar).
type Envelope struct {
	Type    string          `json:"type"`
	ReqID   string          `json:"req_id,omitempty"`
	TS      int64           `json:"ts"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

func NewEnvelope(msgType, reqID string, payload any) (*Envelope, error) {
	var raw json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		raw = b
	}
	return &Envelope{
		Type:    msgType,
		ReqID:   reqID,
		TS:      time.Now().Unix(),
		Payload: raw,
	}, nil
}

// Control plane message types
const (
	// Shared RPC reply
	TypeRPCReply = "rpc_reply"

	// Node <-> Master
	TypeNodeHello        = "node_hello"
	TypeNodeHeartbeat    = "node_heartbeat"
	TypeNodeConfigPush   = "node_config_push"
	TypeAuthLogin        = "auth_login"
	TypeAuthNewProxy     = "auth_new_proxy"
	TypeAuthPing         = "auth_ping"
	TypeAuthNewWorkConn  = "auth_new_work_conn"
	TypeEventCloseProxy  = "event_close_proxy"
	TypeTrafficReport    = "traffic_report"
	TypeKickClient       = "kick_client"
	TypeKickProxy        = "kick_proxy"
	TypeNodeSelfUpdate   = "node_self_update"
	TypeNodeUpdateStatus = "node_update_status"
	TypeReqNodeLogs      = "req_node_logs"
	TypeNodeHTTPSHosts   = "node_https_hosts"

	// Client <-> Master
	TypeClientHello        = "client_hello"
	TypeClientHeartbeat    = "client_heartbeat"
	TypeReqConnectToken    = "req_connect_token"
	TypeSyncTunnels        = "sync_tunnels"
	TypeTunnelStatusReport = "tunnel_status_report"
	TypeForceDisconnect    = "force_disconnect"

	// Master -> UI WebSocket events
	TypeUINodeStatus   = "ui_node_status"
	TypeUIClientStatus = "ui_client_status"
	TypeUITunnelStatus = "ui_tunnel_status"
	TypeUITrafficTick  = "ui_traffic_tick"
)

// Generic RPC reply payload
type RPCReply struct {
	OK    bool            `json:"ok"`
	Error string          `json:"error,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
}

// NodeHelloPayload is sent when mofrp-node connects to Master.
type NodeHelloPayload struct {
	NodeID          uint   `json:"node_id"`
	Version         string `json:"version"`
	OSArch          string `json:"os_arch"`
	ProtocolVersion int    `json:"protocol_version,omitempty"`
}

// NodeHealthMetrics carries host system health telemetry sampled on mofrp-node.
type NodeHealthMetrics struct {
	CPUPercent     float64 `json:"cpu_percent"`
	CPUCores       int     `json:"cpu_cores"`
	MemUsedBytes   uint64  `json:"mem_used_bytes"`
	MemTotalBytes  uint64  `json:"mem_total_bytes"`
	MemPercent     float64 `json:"mem_percent"`
	DiskUsedBytes  uint64  `json:"disk_used_bytes"`
	DiskTotalBytes uint64  `json:"disk_total_bytes"`
	DiskPercent    float64 `json:"disk_percent"`
	Load1          float64 `json:"load_1"`
	Load5          float64 `json:"load_5"`
	Load15         float64 `json:"load_15"`
	UptimeSeconds  uint64  `json:"uptime_seconds"`
	NetRxBps       uint64  `json:"net_rx_bps"`
	NetTxBps       uint64  `json:"net_tx_bps"`
}

// NodeHeartbeatPayload reports node liveness, frps service status, and host system health.
type NodeHeartbeatPayload struct {
	ActiveConns int                `json:"active_conns"`
	ActiveProxy int                `json:"active_proxy"`
	FrpsStatus  string             `json:"frps_status,omitempty"` // running | error | stopped
	FrpsError   string             `json:"frps_error,omitempty"`
	Health      *NodeHealthMetrics `json:"health,omitempty"`
}

// NodeLogEntry represents a single captured runtime log line from mofrp-node / embedded frps.
type NodeLogEntry struct {
	TS      int64  `json:"ts"`
	Time    string `json:"time"`
	Level   string `json:"level"`
	Message string `json:"message"`
}

// ReqNodeLogsReq requests recent runtime logs from an online node (Master -> Node RPC).
type ReqNodeLogsReq struct {
	Limit int `json:"limit"`
}

// ReqNodeLogsResp returns recent runtime logs captured on the node.
type ReqNodeLogsResp struct {
	Logs []NodeLogEntry `json:"logs"`
}

// NodeHTTPSHostsPayload instructs a node which subdomain hosts belong to HTTPS tunnels
// so plain HTTP requests on VhostHTTPPort can be redirected to HTTPS.
type NodeHTTPSHostsPayload struct {
	VhostHTTPSPort int      `json:"vhost_https_port"`
	Hosts          []string `json:"hosts"`
}

// NodeConfigPayload is pushed by Master to configure/reload in-memory frp/server.
type NodeConfigPayload struct {
	ConfigHash      string `json:"config_hash"`
	NodeID          uint   `json:"node_id"`
	Name            string `json:"name"`
	Host            string `json:"host"`
	BindPort        int    `json:"bind_port"`
	VhostHTTPPort   int    `json:"vhost_http_port"`
	VhostHTTPSPort  int    `json:"vhost_https_port"`
	SubDomainHost   string `json:"subdomain_host"`
	AllowPorts      string `json:"allow_ports"`
	AllowProtocols  string `json:"allow_protocols"`
	SharedToken     string `json:"shared_token"` // internal per-node frp auth token, never given to users directly without conn_token
	AutoHTTPS       bool   `json:"auto_https"`
	TLSCertPEM      string `json:"tls_cert_pem,omitempty"`
	TLSKeyPEM       string `json:"tls_key_pem,omitempty"`
	CertFingerprint string `json:"cert_fingerprint,omitempty"`
}

// NodeSelfUpdatePayload instructs a node to download a new binary, verify SHA-256, and atomically self-update.
type NodeSelfUpdatePayload struct {
	Version     string `json:"version"`
	DownloadURL string `json:"download_url"`
	FallbackURL string `json:"fallback_url,omitempty"`
	SHA256      string `json:"sha256"`
}

// NodeUpdateStatusPayload reports OTA self-update progress from Node back to Master.
type NodeUpdateStatusPayload struct {
	NodeID  uint   `json:"node_id"`
	Status  string `json:"status"` // downloading, verifying, restarting, failed
	Message string `json:"message,omitempty"`
	Version string `json:"version,omitempty"`
}

// AuthLoginReq is sent by Node when frps receives a Login plugin callback.
type AuthLoginReq struct {
	NodeID    uint              `json:"node_id"`
	User      string            `json:"user"` // formatted as "c_<clientID>"
	RunID     string            `json:"run_id"`
	Metas     map[string]string `json:"metas"`
	ClientVer string            `json:"client_ver"`
}

// AuthLoginResp tells Node whether to allow Login.
type AuthLoginResp struct {
	Allowed  bool   `json:"allowed"`
	Reject   string `json:"reject,omitempty"`
	ClientID uint   `json:"client_id,omitempty"`
	UserID   uint   `json:"user_id,omitempty"`
}

// AuthNewProxyReq is sent by Node when frps receives a NewProxy plugin callback.
type AuthNewProxyReq struct {
	NodeID        uint              `json:"node_id"`
	User          string            `json:"user"`
	RunID         string            `json:"run_id"`
	ProxyName     string            `json:"proxy_name"`
	ProxyType     string            `json:"proxy_type"`
	RemotePort    int               `json:"remote_port,omitempty"`
	SubDomain     string            `json:"subdomain,omitempty"`
	CustomDomains []string          `json:"custom_domains,omitempty"`
	Metas         map[string]string `json:"metas,omitempty"`
}

// AuthNewProxyResp tells Node whether to allow NewProxy and enforces server-side bandwidth limits.
type AuthNewProxyResp struct {
	Allowed            bool   `json:"allowed"`
	Reject             string `json:"reject,omitempty"`
	TunnelID           uint   `json:"tunnel_id,omitempty"`
	BandwidthLimit     string `json:"bandwidth_limit,omitempty"`      // e.g. "1280KB" (frp format)
	BandwidthLimitMode string `json:"bandwidth_limit_mode,omitempty"` // "server"
}

// AuthPingReq checks whether an active frp client session is still allowed to remain connected.
type AuthPingReq struct {
	NodeID uint   `json:"node_id"`
	User   string `json:"user"`
	RunID  string `json:"run_id"`
}

// AuthPingResp indicates whether Ping is allowed.
type AuthPingResp struct {
	Allowed bool   `json:"allowed"`
	Reject  string `json:"reject,omitempty"`
}

// AuthNewWorkConnReq checks whether a new work connection can be opened.
type AuthNewWorkConnReq struct {
	NodeID uint   `json:"node_id"`
	User   string `json:"user"`
	RunID  string `json:"run_id"`
}

// EventCloseProxyPayload notifies Master when a proxy closes on a Node.
type EventCloseProxyPayload struct {
	NodeID    uint   `json:"node_id"`
	ProxyName string `json:"proxy_name"`
	RunID     string `json:"run_id"`
}

// ProxyTrafficDelta represents incremental traffic for a single proxy.
type ProxyTrafficDelta struct {
	ProxyName string `json:"proxy_name"`
	BytesIn   int64  `json:"bytes_in"`
	BytesOut  int64  `json:"bytes_out"`
	CurConns  int64  `json:"cur_conns"`
}

// TrafficReportPayload is sent periodically from Node to Master.
type TrafficReportPayload struct {
	NodeID  uint                `json:"node_id"`
	Proxies []ProxyTrafficDelta `json:"proxies"`
}

// KickClientPayload instructs Node to reject and disconnect a client.
type KickClientPayload struct {
	ClientID uint   `json:"client_id"`
	UserKey  string `json:"user_key"` // "c_<clientID>"
	RunID    string `json:"run_id,omitempty"`
	Reason   string `json:"reason"`
}

// KickProxyPayload instructs Node to close a specific proxy.
type KickProxyPayload struct {
	ProxyName string `json:"proxy_name"`
	Reason    string `json:"reason"`
}

// ClientHelloPayload is sent when mofrp-client connects to Master.
type ClientHelloPayload struct {
	ClientID        uint   `json:"client_id"`
	Version         string `json:"version"`
	OSArch          string `json:"os_arch"`
	ProtocolVersion int    `json:"protocol_version,omitempty"`
}

// ReqConnectTokenReq requests a 30s one-time connection token for connecting to a specific node.
type ReqConnectTokenReq struct {
	NodeID uint `json:"node_id"`
}

// ReqConnectTokenResp returns the short-lived one-time connection token + node endpoint.
type ReqConnectTokenResp struct {
	NodeID       uint   `json:"node_id"`
	NodeHost     string `json:"node_host"`
	NodeBindPort int    `json:"node_bind_port"`
	SharedToken  string `json:"shared_token"`
	UserKey      string `json:"user_key"`
	ConnToken    string `json:"conn_token"`
	ExpiresAt    int64  `json:"expires_at"`
}

// TunnelSpec is pushed from Master to Client (pure in-memory config, never written to disk).
type TunnelSpec struct {
	ID                 uint   `json:"id"`
	Name               string `json:"name"`
	ProxyName          string `json:"proxy_name"`
	NodeID             uint   `json:"node_id"`
	NodeName           string `json:"node_name"`
	NodeHost           string `json:"node_host"`
	NodeBindPort       int    `json:"node_bind_port"`
	NodeVhostHTTPPort  int    `json:"node_vhost_http_port"`
	NodeVhostHTTPSPort int    `json:"node_vhost_https_port"`
	NodeSubDomainHost  string `json:"node_subdomain_host"`
	NodeAutoHTTPS      bool   `json:"node_auto_https"`
	Protocol           string `json:"protocol"` // tcp, udp, http, https
	LocalIP            string `json:"local_ip"`
	LocalPort          int    `json:"local_port"`
	RemotePort         int    `json:"remote_port"`
	SubDomain          string `json:"subdomain"`
	BandwidthLimitMbps int    `json:"bandwidth_limit_mbps"`
	Enabled            bool   `json:"enabled"`
}

// SyncTunnelsPayload is pushed by Master whenever a client's tunnels change.
type SyncTunnelsPayload struct {
	Revision int64        `json:"revision"`
	Tunnels  []TunnelSpec `json:"tunnels"`
}

// TunnelRuntimeStatus is reported by Client to Master/UI.
type TunnelRuntimeStatus struct {
	TunnelID  uint   `json:"tunnel_id"`
	ProxyName string `json:"proxy_name"`
	Status    string `json:"status"` // running, stopped, connecting, error
	Error     string `json:"error,omitempty"`
}

// TunnelStatusReportPayload reports current tunnel states from Client.
type TunnelStatusReportPayload struct {
	Statuses []TunnelRuntimeStatus `json:"statuses"`
}

// ForceDisconnectPayload instructs Client to disconnect and optionally clear its revoked session.
// Replaced is true when Master displaces an older connection for the same client ID.
type ForceDisconnectPayload struct {
	Reason   string `json:"reason"`
	Revoked  bool   `json:"revoked"`
	Replaced bool   `json:"replaced,omitempty"`
}
