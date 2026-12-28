export interface User {
  id: number;
  username: string;
  role: 'admin' | 'user';
  status: 'active' | 'disabled';
  max_tunnels: number;
  max_bandwidth_mbps: number;
  traffic_quota_bytes: number;
  traffic_used_bytes: number;
  created_at: string;
}

export interface Node {
  id: number;
  name: string;
  host: string;
  bind_port: number;
  vhost_http_port: number;
  vhost_https_port: number;
  subdomain_host: string;
  auto_https: boolean;
  allow_ports: string;
  allow_protocols: string;
  is_public: boolean;
  description: string;
  status: 'online' | 'offline';
  version: string;
  os_arch: string;
  active_conns: number;
  active_proxies: number;
  frps_status?: string;
  frps_error?: string;
  cpu_percent?: number;
  cpu_cores?: number;
  mem_used_bytes?: number;
  mem_total_bytes?: number;
  mem_percent?: number;
  disk_used_bytes?: number;
  disk_total_bytes?: number;
  disk_percent?: number;
  load_1?: number;
  load_5?: number;
  load_15?: number;
  uptime_seconds?: number;
  net_rx_bps?: number;
  net_tx_bps?: number;
  update_status?: string;
  update_message?: string;
  last_seen_at?: string;
}

export interface NodeLogEntry {
  ts: number;
  time: string;
  level: 'info' | 'warn' | 'error' | string;
  message: string;
}

export interface Client {
  id: number;
  user_id: number;
  name: string;
  device_uid: string;
  os_arch: string;
  version: string;
  status: 'online' | 'grace' | 'offline';
  last_ip: string;
  last_seen_at?: string;
  created_at: string;
  user?: User;
}

export type TunnelProtocol = 'tcp' | 'udp' | 'http' | 'https';

export interface Tunnel {
  id: number;
  user_id: number;
  client_id?: number;
  node_id: number;
  name: string;
  proxy_name: string;
  protocol: TunnelProtocol;
  local_ip: string;
  local_port: number;
  remote_port: number;
  subdomain: string;
  bandwidth_limit_mbps: number;
  enabled: boolean;
  run_status: 'running' | 'connecting' | 'stopped' | 'error';
  last_error: string;
  traffic_in_bytes: number;
  traffic_out_bytes: number;
  cur_conns: number;
  created_at: string;
  node?: Node;
  client?: Client;
  user?: User;
}

export interface InviteCode {
  id: number;
  code: string;
  created_by: number;
  max_uses: number;
  used_count: number;
  expires_at?: string;
  created_at: string;
}

export interface SystemSettings {
  id: number;
  site_name: string;
  registration_mode: 'closed' | 'invite' | 'open';
  default_max_tunnels: number;
  default_max_bandwidth_mbps: number;
  default_traffic_quota_gb: number;
  reserved_subdomains: string;
  github_repo: string;
  github_mirror: string;
  use_github_mirror: boolean;
  update_proxy_url: string;
  synced_version: string;
  download_base_url: string;
}

export interface DNSProvider {
  id: number;
  name: string;
  provider: string;
  token_preview: string;
  email: string;
  use_staging: boolean;
  created_at: string;
}

export interface Certificate {
  id: number;
  node_id: number;
  provider_id?: number | null;
  domain: string;
  source: 'acme' | 'manual';
  fingerprint: string;
  not_after?: string | null;
  status: 'valid' | 'issuing' | 'error' | 'expired' | 'pending';
  last_error: string;
  auto_renew: boolean;
  updated_at: string;
  node?: Node;
  provider?: DNSProvider;
}

export interface DownloadItem {
  name: string;
  size: number;
  sha256: string;
  updated_at: string;
}

export interface SyncedComponents {
  master: boolean;
  node: boolean;
  client: boolean;
  desktop: boolean;
}

export interface SystemVersionInfo {
  version: string;
  synced_version: string;
  synced_components?: SyncedComponents;
  downloads: DownloadItem[];
  github_repo?: string;
  github_mirror?: string;
  use_github_mirror?: boolean;
  update_proxy_url?: string;
  download_base_url?: string;
}

export interface UpdateCheckResult {
  current_version: string;
  latest_version: string;
  synced_version: string;
  has_update: boolean;
  component_changed?: boolean;
  components?: SyncedComponents;
  release_url: string;
  release_notes: string;
  published_at: string;
  assets: string[];
  use_github_mirror: boolean;
  github_mirror: string;
  github_repo: string;
  update_proxy_url?: string;
}

export interface SyncResult {
  version: string;
  synced: string[];
  skipped?: string[];
  restarting?: boolean;
}

export interface AuditLog {
  id: number;
  actor_id: number;
  actor_name: string;
  action: string;
  target: string;
  detail: string;
  ip: string;
  created_at: string;
}

export type TrafficRangePreset =
  | '6h'
  | '24h'
  | 'today'
  | '7d'
  | '30d'
  | 'this_month'
  | '90d'
  | 'custom';

export interface DashboardQuery {
  range?: TrafficRangePreset;
  start?: string;
  end?: string;
  tz_offset?: number;
}

export interface TrafficRangeInfo {
  preset: TrafficRangePreset;
  start_ts: number;
  end_ts: number;
  granularity: 'hour' | 'day' | 'month';
}

export interface UserQuotaSummary {
  max_tunnels: number;
  used_tunnels: number;
  max_bandwidth_mbps: number;
  traffic_quota_bytes: number;
  traffic_used_bytes: number;
}

export interface TrafficPoint {
  hour: string;
  label?: string;
  ts: number;
  bytes_in: number;
  bytes_out: number;
}

export interface DashboardData {
  nodes: { total: number; online: number };
  clients: { total: number; online: number };
  tunnels: { total: number; running: number };
  users_total: number;
  traffic_24h_in: number;
  traffic_24h_out: number;
  traffic_range_in?: number;
  traffic_range_out?: number;
  traffic_range?: TrafficRangeInfo;
  traffic_series: TrafficPoint[];
  user_quota_bytes: number;
  user_used_bytes: number;
  user_quota?: UserQuotaSummary;
}

export interface TunnelPayload {
  user_id?: number;
  node_id: number;
  name: string;
  protocol: TunnelProtocol;
  local_ip: string;
  local_port: number;
  remote_port: number;
  subdomain: string;
  bandwidth_limit_mbps: number;
  enabled?: boolean;
}

export interface TunnelCheckResult {
  valid: boolean;
  message: string;
  warning?: string;
  allocated_port?: number;
  endpoint?: string;
  auto_https: boolean;
}
