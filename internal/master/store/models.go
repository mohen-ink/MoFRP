package store

import (
	"time"
)

const (
	RoleAdmin = "admin"
	RoleUser  = "user"

	UserStatusActive   = "active"
	UserStatusDisabled = "disabled"

	RegisterClosed = "closed"
	RegisterInvite = "invite"
	RegisterOpen   = "open"

	NodeStatusOnline  = "online"
	NodeStatusOffline = "offline"

	ClientStatusOnline  = "online"
	ClientStatusGrace   = "grace"
	ClientStatusOffline = "offline"

	TunnelRunRunning    = "running"
	TunnelRunConnecting = "connecting"
	TunnelRunStopped    = "stopped"
	TunnelRunError      = "error"

	CertStatusValid   = "valid"
	CertStatusIssuing = "issuing"
	CertStatusError   = "error"
	CertStatusExpired = "expired"
)

// SystemSetting stores singleton global configuration (ID = 1).
type SystemSetting struct {
	ID                    uint      `gorm:"primaryKey" json:"id"`
	SiteName              string    `gorm:"size:64;not null;default:MoFRP" json:"site_name"`
	RegistrationMode      string    `gorm:"size:16;not null;default:closed" json:"registration_mode"` // closed | invite | open
	DefaultMaxTunnels     int       `gorm:"not null;default:10" json:"default_max_tunnels"`
	DefaultMaxBandwidth   int       `gorm:"not null;default:20" json:"default_max_bandwidth_mbps"`
	DefaultTrafficQuotaGB int64     `gorm:"not null;default:100" json:"default_traffic_quota_gb"`
	ReservedSubdomains    string    `gorm:"type:text;not null" json:"reserved_subdomains"` // comma separated
	JWTSecret             string    `gorm:"size:128" json:"-"`
	TokenSecret           string    `gorm:"size:128" json:"-"`
	EncKey                string    `gorm:"size:128" json:"-"`
	GitHubRepo            string    `gorm:"size:128;not null;default:mohen-ink/MoFRP" json:"github_repo"`
	GitHubMirror          string    `gorm:"size:255;not null;default:https://ghfast.top/" json:"github_mirror"`
	UseGitHubMirror       bool      `gorm:"not null;default:true" json:"use_github_mirror"`
	UpdateProxyURL        string    `gorm:"size:255" json:"update_proxy_url"`
	SyncedVersion         string    `gorm:"size:32" json:"synced_version"`
	SyncedComponents      string    `gorm:"size:255" json:"synced_components"` // JSON of release.Components
	DownloadBaseURL       string    `gorm:"size:255" json:"download_base_url"`
	UpdatedAt             time.Time `json:"updated_at"`
}

// User represents a platform account.
type User struct {
	ID                uint      `gorm:"primaryKey" json:"id"`
	Username          string    `gorm:"size:64;uniqueIndex;not null" json:"username"`
	PasswordHash      string    `gorm:"size:255;not null" json:"-"`
	LaunchKeyHash     string    `gorm:"size:128;index" json:"-"`
	Role              string    `gorm:"size:16;not null;default:user" json:"role"`
	Status            string    `gorm:"size:16;not null;default:active" json:"status"`
	MaxTunnels        int       `gorm:"not null;default:10" json:"max_tunnels"`        // 0 = unlimited
	MaxBandwidthMbps  int       `gorm:"not null;default:20" json:"max_bandwidth_mbps"` // 0 = unlimited
	TrafficQuotaBytes int64     `gorm:"not null;default:0" json:"traffic_quota_bytes"` // 0 = unlimited
	TrafficUsedBytes  int64     `gorm:"not null;default:0" json:"traffic_used_bytes"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// InviteCode supports invite-only registration mode.
type InviteCode struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	Code      string     `gorm:"size:64;uniqueIndex;not null" json:"code"`
	CreatedBy uint       `gorm:"index;not null" json:"created_by"`
	MaxUses   int        `gorm:"not null;default:1" json:"max_uses"`
	UsedCount int        `gorm:"not null;default:0" json:"used_count"`
	ExpiresAt *time.Time `json:"expires_at"`
	CreatedAt time.Time  `json:"created_at"`
}

// Node represents a centrally managed mofrp-node server.
type Node struct {
	ID             uint       `gorm:"primaryKey" json:"id"`
	Name           string     `gorm:"size:64;uniqueIndex;not null" json:"name"`
	Host           string     `gorm:"size:255;not null" json:"host"`
	BindPort       int        `gorm:"not null;default:7000" json:"bind_port"`
	VhostHTTPPort  int        `gorm:"column:vhost_http_port;not null;default:0" json:"vhost_http_port"`
	VhostHTTPSPort int        `gorm:"column:vhost_https_port;not null;default:0" json:"vhost_https_port"`
	SubDomainHost  string     `gorm:"size:255" json:"subdomain_host"`
	AutoHTTPS      bool       `gorm:"column:auto_https;not null;default:false" json:"auto_https"`
	AllowPorts     string     `gorm:"size:255;not null;default:10000-20000" json:"allow_ports"`
	AllowProtocols string     `gorm:"size:64;not null;default:tcp,udp,http,https" json:"allow_protocols"`
	SecretHash     string     `gorm:"size:128;not null" json:"-"`
	SharedToken    string     `gorm:"size:128;not null" json:"-"` // internal frps auth token pushed to node & short-lived client connect
	IsPublic       bool       `gorm:"not null;default:true" json:"is_public"`
	Description    string     `gorm:"size:255" json:"description"`
	Status         string     `gorm:"size:16;not null;default:offline" json:"status"`
	Version        string     `gorm:"size:32" json:"version"`
	OSArch         string     `gorm:"size:32" json:"os_arch"`
	ActiveConns    int        `gorm:"not null;default:0" json:"active_conns"`
	ActiveProxies  int        `gorm:"not null;default:0" json:"active_proxies"`
	FrpsStatus     string     `gorm:"size:16;not null;default:''" json:"frps_status"`
	FrpsError      string     `gorm:"size:512;not null;default:''" json:"frps_error"`
	CPUPercent     float64    `gorm:"not null;default:0" json:"cpu_percent"`
	CPUCores       int        `gorm:"not null;default:0" json:"cpu_cores"`
	MemUsedBytes   uint64     `gorm:"not null;default:0" json:"mem_used_bytes"`
	MemTotalBytes  uint64     `gorm:"not null;default:0" json:"mem_total_bytes"`
	MemPercent     float64    `gorm:"not null;default:0" json:"mem_percent"`
	DiskUsedBytes  uint64     `gorm:"not null;default:0" json:"disk_used_bytes"`
	DiskTotalBytes uint64     `gorm:"not null;default:0" json:"disk_total_bytes"`
	DiskPercent    float64    `gorm:"not null;default:0" json:"disk_percent"`
	Load1          float64    `gorm:"not null;default:0" json:"load_1"`
	Load5          float64    `gorm:"not null;default:0" json:"load_5"`
	Load15         float64    `gorm:"not null;default:0" json:"load_15"`
	UptimeSeconds  uint64     `gorm:"not null;default:0" json:"uptime_seconds"`
	NetRxBps       uint64     `gorm:"not null;default:0" json:"net_rx_bps"`
	NetTxBps       uint64     `gorm:"not null;default:0" json:"net_tx_bps"`
	UpdateStatus   string     `gorm:"size:32" json:"update_status"`
	UpdateMessage  string     `gorm:"size:255" json:"update_message"`
	LastSeenAt     *time.Time `json:"last_seen_at"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// UserNodePermission grants a specific user access to a non-public node.
type UserNodePermission struct {
	UserID uint `gorm:"primaryKey" json:"user_id"`
	NodeID uint `gorm:"primaryKey" json:"node_id"`
}

// Client represents a bound desktop or headless CLI device owned by a user.
type Client struct {
	ID               uint       `gorm:"primaryKey" json:"id"`
	UserID           uint       `gorm:"index;not null" json:"user_id"`
	Name             string     `gorm:"size:128;not null" json:"name"`
	DeviceUID        string     `gorm:"size:128;index;not null" json:"device_uid"`
	OSArch           string     `gorm:"size:64" json:"os_arch"`
	Version          string     `gorm:"size:32" json:"version"`
	SessionTokenHash string     `gorm:"size:128;index" json:"-"`
	Status           string     `gorm:"size:16;not null;default:offline" json:"status"`
	LastIP           string     `gorm:"size:64" json:"last_ip"`
	LastSeenAt       *time.Time `json:"last_seen_at"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`

	User *User `gorm:"foreignKey:UserID" json:"user,omitempty"`
}

// Tunnel represents a single port or wildcard-subdomain forwarding rule owned by a user account.
type Tunnel struct {
	ID                 uint      `gorm:"primaryKey" json:"id"`
	UserID             uint      `gorm:"index;not null" json:"user_id"`
	ClientID           uint      `gorm:"index;not null;default:0" json:"client_id"` // deprecated: tunnels are account-scoped (0 = unbound)
	NodeID             uint      `gorm:"index;not null" json:"node_id"`
	Name               string    `gorm:"size:64;not null" json:"name"`
	ProxyName          string    `gorm:"size:64;uniqueIndex;not null" json:"proxy_name"` // t_<id>
	Protocol           string    `gorm:"size:16;not null" json:"protocol"`               // tcp | udp | http | https (stcp/xtcp reserved)
	LocalIP            string    `gorm:"size:64;not null;default:127.0.0.1" json:"local_ip"`
	LocalPort          int       `gorm:"not null" json:"local_port"`
	RemotePort         int       `gorm:"index;not null;default:0" json:"remote_port"`
	SubDomain          string    `gorm:"size:64;index" json:"subdomain"`
	SecretKey          string    `gorm:"size:128" json:"-"`                              // reserved for future STCP/XTCP
	BandwidthLimitMbps int       `gorm:"not null;default:0" json:"bandwidth_limit_mbps"` // 0 = inherit user limit
	Enabled            bool      `gorm:"not null;default:true" json:"enabled"`
	RunStatus          string    `gorm:"size:16;not null;default:stopped" json:"run_status"`
	LastError          string    `gorm:"size:255" json:"last_error"`
	TrafficInBytes     int64     `gorm:"not null;default:0" json:"traffic_in_bytes"`
	TrafficOutBytes    int64     `gorm:"not null;default:0" json:"traffic_out_bytes"`
	CurConns           int64     `gorm:"not null;default:0" json:"cur_conns"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`

	// Preloaded relations for convenience in API responses
	Node *Node `gorm:"foreignKey:NodeID" json:"node,omitempty"`
	User *User `gorm:"foreignKey:UserID" json:"user,omitempty"`
}

// TrafficHourly aggregates hourly traffic deltas for dashboard charts.
type TrafficHourly struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	BucketHour time.Time `gorm:"uniqueIndex:idx_traffic_bucket;not null" json:"bucket_hour"`
	UserID     uint      `gorm:"index;not null" json:"user_id"`
	NodeID     uint      `gorm:"index;not null" json:"node_id"`
	TunnelID   uint      `gorm:"uniqueIndex:idx_traffic_bucket;not null" json:"tunnel_id"`
	BytesIn    int64     `gorm:"not null;default:0" json:"bytes_in"`
	BytesOut   int64     `gorm:"not null;default:0" json:"bytes_out"`
}

// AuditLog records security and operational events.
type AuditLog struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	ActorID   uint      `gorm:"index" json:"actor_id"`
	ActorName string    `gorm:"size:64" json:"actor_name"`
	Action    string    `gorm:"size:64;index;not null" json:"action"`
	Target    string    `gorm:"size:128" json:"target"`
	Detail    string    `gorm:"type:text" json:"detail"`
	IP        string    `gorm:"size:64" json:"ip"`
	CreatedAt time.Time `gorm:"index" json:"created_at"`
}

// DNSProvider stores encrypted DNS API credentials (e.g., Cloudflare) for ACME DNS-01 issuance.
type DNSProvider struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	Name         string    `gorm:"size:64;uniqueIndex;not null" json:"name"`
	Provider     string    `gorm:"size:32;not null;default:cloudflare" json:"provider"` // cloudflare
	APITokenEnc  string    `gorm:"type:text;not null" json:"-"`
	TokenPreview string    `gorm:"size:32" json:"token_preview"`
	Email        string    `gorm:"size:128;not null" json:"email"`
	UseStaging   bool      `gorm:"not null;default:false" json:"use_staging"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// Certificate stores a wildcard TLS certificate bound to a node (pushed in-memory to mofrp-node).
type Certificate struct {
	ID            uint       `gorm:"primaryKey" json:"id"`
	NodeID        uint       `gorm:"uniqueIndex;not null" json:"node_id"`
	ProviderID    *uint      `gorm:"index" json:"provider_id"`
	Domain        string     `gorm:"size:255;not null" json:"domain"`             // e.g. *.node1.example.com
	Source        string     `gorm:"size:16;not null;default:acme" json:"source"` // acme | manual
	CertPEM       string     `gorm:"type:text" json:"-"`
	KeyPEMEnc     string     `gorm:"type:text" json:"-"`
	AccountKeyEnc string     `gorm:"type:text" json:"-"`
	Fingerprint   string     `gorm:"size:64" json:"fingerprint"`
	NotAfter      *time.Time `json:"not_after"`
	Status        string     `gorm:"size:16;not null;default:pending" json:"status"` // valid | issuing | error | expired
	LastError     string     `gorm:"type:text" json:"last_error"`
	AutoRenew     bool       `gorm:"not null;default:true" json:"auto_renew"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`

	Node     *Node        `gorm:"foreignKey:NodeID" json:"node,omitempty"`
	Provider *DNSProvider `gorm:"foreignKey:ProviderID" json:"provider,omitempty"`
}
