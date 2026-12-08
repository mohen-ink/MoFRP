import type {
  AuditLog,
  Client,
  DashboardData,
  InviteCode,
  Node,
  SystemSettings,
  Tunnel,
  TunnelPayload,
  User,
} from './types';

export class ApiClient {
  constructor(
    private getBaseUrl: () => string,
    private getToken: () => string | null,
    private onUnauthorized?: () => void
  ) {}

  private async request<T>(path: string, init: RequestInit = {}): Promise<T> {
    const base = this.getBaseUrl().replace(/\/+$/, '');
    const token = this.getToken();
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
    if (resp.status === 401 && this.onUnauthorized) {
      this.onUnauthorized();
    }
    if (!resp.ok) {
      throw new Error(data?.error || `HTTP ${resp.status}`);
    }
    return data as T;
  }

  publicSettings() {
    return this.request<{ site_name: string; registration_mode: 'closed' | 'invite' | 'open' }>('/api/public/settings');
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

  changePassword(old_password: string, new_password: string) {
    return this.request<{ ok: boolean }>('/api/auth/password', {
      method: 'PUT',
      body: JSON.stringify({ old_password, new_password }),
    });
  }

  dashboard() {
    return this.request<DashboardData>('/api/dashboard');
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
  listTunnels(params?: { client_id?: number; node_id?: number; mine?: boolean }) {
    const q = new URLSearchParams();
    if (params?.client_id) q.set('client_id', String(params.client_id));
    if (params?.node_id) q.set('node_id', String(params.node_id));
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
    return this.request<{ user: User }>(`/api/users/${id}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    });
  }

  resetUserTraffic(id: number) {
    return this.request<{ ok: boolean }>(`/api/users/${id}/reset-traffic`, { method: 'POST' });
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
}
