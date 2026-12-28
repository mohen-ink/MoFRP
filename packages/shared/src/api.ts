import type {
  AuditLog,
  Certificate,
  Client,
  DashboardData,
  DashboardQuery,
  DNSProvider,
  DownloadItem,
  InviteCode,
  Node,
  NodeLogEntry,
  SyncResult,
  SystemSettings,
  SystemVersionInfo,
  Tunnel,
  TunnelCheckResult,
  TunnelPayload,
  UpdateCheckResult,
  User,
} from './types';

export class ApiClient {
  constructor(
    private getBaseUrl: () => string,
    private getToken: () => string | null,
    private onUnauthorized?: () => void,
    private onRefreshToken?: () => Promise<string | null>
  ) {}

  private async request<T>(
    path: string,
    init: RequestInit = {},
    retried = false,
    tokenOverride?: string | null
  ): Promise<T> {
    const base = this.getBaseUrl().replace(/\/+$/, '');
    const token = tokenOverride !== undefined ? tokenOverride : this.getToken();
    const headers: Record<string, string> = {
      'Content-Type': 'application/json',
      ...(init.headers as Record<string, string>),
    };
    if (token) {
      headers['Authorization'] = `Bearer ${token}`;
    }
    const resp = await fetch(`${base}${path}`, { ...init, headers });
    const text = await resp.text();
    let data: any = {};
    try {
      data = text ? JSON.parse(text) : {};
    } catch {
      data = { error: text };
    }
    if (resp.status === 401 && !retried && this.onRefreshToken) {
      const refreshed = await this.onRefreshToken();
      if (refreshed) {
        return this.request<T>(path, init, true, refreshed);
      }
    }
    if (resp.status === 401 && this.onUnauthorized) {
      this.onUnauthorized();
    }
    if (!resp.ok) {
      const err = new Error(data?.error || `HTTP ${resp.status}`) as Error & { status?: number };
      err.status = resp.status;
      throw err;
    }
    return data as T;
  }

  publicSettings() {
    return this.request<{ site_name: string; registration_mode: 'closed' | 'invite' | 'open'; version?: string }>('/api/public/settings');
  }

  login(username: string, password: string) {
    return this.request<{ token: string; user: User }>('/api/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    });
  }

  register(username: string, password: string, invite_code?: string) {
    return this.request<{ token: string; user: User }>('/api/auth/register', {
      method: 'POST',
      body: JSON.stringify({ username, password, invite_code }),
    });
  }

  me() {
    return this.request<{ user: User }>('/api/auth/me');
  }

  updateProfile(username: string) {
    return this.request<{ user: User; token: string }>('/api/auth/profile', {
      method: 'PUT',
      body: JSON.stringify({ username }),
    });
  }

  changePassword(old_password: string, new_password: string) {
    return this.request<{ ok: boolean }>('/api/auth/password', {
      method: 'PUT',
      body: JSON.stringify({ old_password, new_password }),
    });
  }

  dashboard(query?: DashboardQuery) {
    const qs = new URLSearchParams();
    if (query?.range) qs.set('range', query.range);
    if (query?.start) qs.set('start', query.start);
    if (query?.end) qs.set('end', query.end);
    if (typeof query?.tz_offset === 'number') qs.set('tz_offset', String(query.tz_offset));
    const q = qs.toString();
    return this.request<DashboardData>(`/api/dashboard${q ? `?${q}` : ''}`);
  }

  // Nodes
  listNodes() {
    return this.request<{ nodes: Node[] }>('/api/nodes');
  }

  createNode(payload: Partial<Node>) {
    return this.request<{ node: Node; secret: string }>('/api/nodes', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  }

  updateNode(id: number, payload: Partial<Node>) {
    return this.request<{ node: Node }>(`/api/nodes/${id}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    });
  }

  deleteNode(id: number) {
    return this.request<{ ok: boolean }>(`/api/nodes/${id}`, { method: 'DELETE' });
  }

  resetNodeSecret(id: number) {
    return this.request<{ secret: string }>(`/api/nodes/${id}/reset-secret`, { method: 'POST' });
  }

  triggerNodeUpdate(id: number) {
    return this.request<{ ok: boolean; task: { version: string; download_url: string } }>(
      `/api/nodes/${id}/update`,
      { method: 'POST' }
    );
  }

  getNodeLogs(id: number, lines = 200) {
    return this.request<{ logs: NodeLogEntry[] }>(`/api/nodes/${id}/logs?lines=${lines}`);
  }

  getNodePermissions(id: number) {
    return this.request<{ user_ids: number[] }>(`/api/nodes/${id}/permissions`);
  }

  setNodePermissions(id: number, user_ids: number[]) {
    return this.request<{ ok: boolean }>(`/api/nodes/${id}/permissions`, {
      method: 'PUT',
      body: JSON.stringify({ user_ids }),
    });
  }

  // Clients
  listClients(mine = false) {
    return this.request<{ clients: Client[] }>(`/api/clients${mine ? '?mine=1' : ''}`);
  }

  renameClient(id: number, name: string) {
    return this.request<{ client: Client }>(`/api/clients/${id}`, {
      method: 'PUT',
      body: JSON.stringify({ name }),
    });
  }

  revokeClient(id: number) {
    return this.request<{ ok: boolean }>(`/api/clients/${id}/revoke`, { method: 'POST' });
  }

  deleteClient(id: number) {
    return this.request<{ ok: boolean }>(`/api/clients/${id}`, { method: 'DELETE' });
  }

  // Tunnels
  listTunnels(params?: { node_id?: number; user_id?: number; mine?: boolean }) {
    const q = new URLSearchParams();
    if (params?.node_id) q.set('node_id', String(params.node_id));
    if (params?.user_id) q.set('user_id', String(params.user_id));
    if (params?.mine) q.set('mine', '1');
    const qs = q.toString();
    return this.request<{ tunnels: Tunnel[] }>(`/api/tunnels${qs ? `?${qs}` : ''}`);
  }

  createTunnel(payload: TunnelPayload) {
    return this.request<{ tunnel: Tunnel }>('/api/tunnels', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  }

  checkTunnelTarget(params: {
    node_id: number;
    protocol: string;
    remote_port?: number;
    subdomain?: string;
    exclude_id?: number;
  }) {
    const q = new URLSearchParams();
    q.set('node_id', String(params.node_id || 0));
    q.set('protocol', params.protocol);
    if (params.remote_port !== undefined) q.set('remote_port', String(params.remote_port));
    if (params.subdomain !== undefined) q.set('subdomain', params.subdomain);
    if (params.exclude_id) q.set('exclude_id', String(params.exclude_id));
    return this.request<TunnelCheckResult>(`/api/tunnels/check?${q.toString()}`);
  }

  updateTunnel(id: number, payload: Partial<TunnelPayload>) {
    return this.request<{ tunnel: Tunnel }>(`/api/tunnels/${id}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    });
  }

  toggleTunnel(id: number) {
    return this.request<{ tunnel: Tunnel }>(`/api/tunnels/${id}/toggle`, { method: 'POST' });
  }

  deleteTunnel(id: number) {
    return this.request<{ ok: boolean }>(`/api/tunnels/${id}`, { method: 'DELETE' });
  }

  // Users & Invites (Admin)
  listUsers() {
    return this.request<{ users: User[] }>('/api/users');
  }

  createUser(payload: {
    username: string;
    password: string;
    role: 'admin' | 'user';
    max_tunnels: number;
    max_bandwidth_mbps: number;
    traffic_quota_bytes: number;
  }) {
    return this.request<{ user: User }>('/api/users', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  }

  updateUser(id: number, payload: Partial<User> & { password?: string }) {
    return this.request<{ user: User; token?: string }>(`/api/users/${id}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    });
  }

  resetUserTraffic(id: number) {
    return this.request<{ ok: boolean }>(`/api/users/${id}/reset-traffic`, { method: 'POST' });
  }

  addUserTraffic(id: number, delta_bytes: number) {
    return this.request<{ user: User }>(`/api/users/${id}/add-traffic`, {
      method: 'POST',
      body: JSON.stringify({ delta_bytes }),
    });
  }

  generateUserLaunchCode(id: number, master_url?: string) {
    return this.request<{ launch_code: string; master_url: string; username: string; user_id: number }>(
      `/api/users/${id}/launch-code`,
      {
        method: 'POST',
        body: JSON.stringify(master_url ? { master_url } : {}),
      }
    );
  }

  deleteUser(id: number) {
    return this.request<{ ok: boolean }>(`/api/users/${id}`, { method: 'DELETE' });
  }

  listInvites() {
    return this.request<{ invites: InviteCode[] }>('/api/invites');
  }

  createInvite(max_uses: number, expires_hours: number) {
    return this.request<{ invite: InviteCode }>('/api/invites', {
      method: 'POST',
      body: JSON.stringify({ max_uses, expires_hours }),
    });
  }

  deleteInvite(id: number) {
    return this.request<{ ok: boolean }>(`/api/invites/${id}`, { method: 'DELETE' });
  }

  // Settings & Audit
  getSettings() {
    return this.request<{ settings: SystemSettings }>('/api/settings');
  }

  updateSettings(payload: Partial<SystemSettings>) {
    return this.request<{ settings: SystemSettings }>('/api/settings', {
      method: 'PUT',
      body: JSON.stringify(payload),
    });
  }

  listAuditLogs(action = '') {
    const qs = action ? `?action=${encodeURIComponent(action)}` : '';
    return this.request<{ logs: AuditLog[] }>(`/api/audit-logs${qs}`);
  }

  // DNS Providers & Certificates (Admin)
  listDNSProviders() {
    return this.request<{ providers: DNSProvider[] }>('/api/dns-providers');
  }

  createDNSProvider(payload: {
    name: string;
    provider?: string;
    api_token: string;
    email: string;
    use_staging?: boolean;
  }) {
    return this.request<{ provider: DNSProvider }>('/api/dns-providers', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  }

  deleteDNSProvider(id: number) {
    return this.request<{ ok: boolean }>(`/api/dns-providers/${id}`, { method: 'DELETE' });
  }

  listCertificates() {
    return this.request<{ certificates: Certificate[] }>('/api/certificates');
  }

  issueCertificate(node_id: number, provider_id: number) {
    return this.request<{ certificate: Certificate }>('/api/certificates/issue', {
      method: 'POST',
      body: JSON.stringify({ node_id, provider_id }),
    });
  }

  uploadManualCertificate(node_id: number, cert_pem: string, key_pem: string) {
    return this.request<{ certificate: Certificate }>('/api/certificates/manual', {
      method: 'POST',
      body: JSON.stringify({ node_id, cert_pem, key_pem }),
    });
  }

  renewCertificate(id: number) {
    return this.request<{ certificate: Certificate }>(`/api/certificates/${id}/renew`, {
      method: 'POST',
    });
  }

  deleteCertificate(id: number) {
    return this.request<{ ok: boolean }>(`/api/certificates/${id}`, { method: 'DELETE' });
  }

  // System Updates & Built-in Download Repository (Admin)
  getSystemVersion() {
    return this.request<SystemVersionInfo>('/api/system/version');
  }

  checkUpdate(use_mirror?: boolean, mirror?: string, proxy_url?: string) {
    const q = new URLSearchParams();
    if (use_mirror !== undefined) q.set('use_mirror', use_mirror ? '1' : '0');
    if (mirror) q.set('mirror', mirror);
    if (proxy_url !== undefined) q.set('proxy_url', proxy_url);
    const qs = q.toString();
    return this.request<UpdateCheckResult>(`/api/system/update/check${qs ? `?${qs}` : ''}`);
  }

  syncDownloads(payload?: { tag?: string; use_mirror?: boolean; mirror_url?: string; proxy_url?: string }) {
    return this.request<SyncResult>('/api/system/update/sync', {
      method: 'POST',
      body: JSON.stringify(payload || {}),
    });
  }

  selfUpdateMaster(payload?: { tag?: string; use_mirror?: boolean; mirror_url?: string; proxy_url?: string }) {
    return this.request<SyncResult>('/api/system/update/master', {
      method: 'POST',
      body: JSON.stringify(payload || {}),
    });
  }

  listDownloads() {
    return this.request<{ synced_version: string; downloads: DownloadItem[] }>('/api/system/downloads');
  }
}
