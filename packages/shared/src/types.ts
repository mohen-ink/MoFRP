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
  allow_ports: string;
  allow_protocols: string;
  is_public: boolean;
  description: string;
  status: 'online' | 'offline';
  version: string;
  os_arch: string;
  active_conns: number;
  active_proxies: number;
  last_seen_at?: string;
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
}

export type TunnelProtocol = 'tcp' | 'udp' | 'http' | 'https';

export interface Tunnel {
  id: number;
  user_id: number;
  client_id: number;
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

export interface TrafficPoint {
  hour: string;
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
  traffic_series: TrafficPoint[];
  user_quota_bytes: number;
  user_used_bytes: number;
}

export interface TunnelPayload {
  client_id: number;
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
