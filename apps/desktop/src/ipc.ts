import { invoke } from '@tauri-apps/api/core';

export interface SidecarInfo {
  addr: string;
  token: string;
  error?: string | null;
}

export interface EngineSession {
  master_url: string;
  username: string;
  role: 'admin' | 'user';
  jwt_token: string;
  client_id: number;
  device_name: string;
  device_uid: string;
}

export interface TunnelRuntimeStatus {
  tunnel_id: number;
  proxy_name: string;
  status: 'running' | 'connecting' | 'stopped' | 'error';
  error?: string;
}

export interface LogEntry {
  ts: number;
  time: string;
  level: string;
  message: string;
}

export interface ClientUpdateConfig {
  github_repo: string;
  use_github_mirror: boolean;
  github_mirror: string;
  proxy_url: string;
}

export interface ClientUpdateOptions {
  tag?: string;
  github_repo?: string;
  use_github_mirror?: boolean;
  github_mirror?: string;
  proxy_url?: string;
  mode?: 'desktop' | 'cli';
}

export interface ClientUpdateCheckResult {
  current_version: string;
  latest_version: string;
  has_update: boolean;
  component?: string;
  component_changed?: boolean;
  release_url: string;
  release_notes: string;
  published_at: string;
  asset_name: string;
  github_repo: string;
  use_github_mirror: boolean;
  github_mirror: string;
  proxy_url: string;
}

export interface ClientUpdateProgress {
  active: boolean;
  stage: 'idle' | 'checking' | 'downloading' | 'verifying' | 'ready' | 'replaced' | 'error';
  version?: string;
  asset_name?: string;
  downloaded_bytes: number;
  total_bytes: number;
  message?: string;
  error?: string;
  installer_path?: string;
}

export interface EngineState {
  version?: string;
  logged_in: boolean;
  connected: boolean;
  paused: boolean;
  displaced?: boolean;
  displaced_reason?: string;
  last_error?: string;
  session?: EngineSession;
  statuses: TunnelRuntimeStatus[];
  update?: ClientUpdateProgress;
}

export class IPCRequestError extends Error {
  constructor(message: string, public status: number, public code?: string) {
    super(message);
    this.name = 'IPCRequestError';
  }
}

export async function launchInstallerAndQuit(installerPath: string): Promise<void> {
  await invoke('launch_installer_and_quit', { installerPath });
}

export async function getSidecarInfo(): Promise<SidecarInfo> {
  try {
    return await invoke<SidecarInfo>('get_sidecar_info');
  } catch {
    // Browser dev fallback if running vite standalone without Tauri host
    const addr = localStorage.getItem('mofrp_dev_ipc_addr') || '';
    const token = localStorage.getItem('mofrp_dev_ipc_token') || '';
    return {
      addr,
      token,
      error: addr ? null : '未检测到 Tauri 宿主环境',
    };
  }
}

export class SidecarIPC {
  constructor(private addr: string, private token: string) {}

  private async req<T>(path: string, method: 'GET' | 'POST' = 'GET', body?: unknown): Promise<T> {
    const resp = await fetch(`http://${this.addr}${path}`, {
      method,
      headers: {
        'Content-Type': 'application/json',
        'X-MoFRP-IPC-Token': this.token,
      },
      body: body ? JSON.stringify(body) : undefined,
    });
    const data = await resp.json().catch(() => ({}));
    if (!resp.ok) {
      throw new IPCRequestError(data?.error || `IPC HTTP ${resp.status}`, resp.status, data?.code);
    }
    return data as T;
  }

  status() {
    return this.req<EngineState>('/ipc/status');
  }

  login(
    payload:
      | {
          launch_code: string;
          device_name?: string;
        }
      | {
          master_url: string;
          username: string;
          password: string;
          device_name?: string;
        }
  ) {
    return this.req<EngineState>('/ipc/login', 'POST', payload);
  }

  logout() {
    return this.req<EngineState>('/ipc/logout', 'POST');
  }

  pause() {
    return this.req<EngineState>('/ipc/pause', 'POST');
  }

  resume() {
    return this.req<EngineState>('/ipc/resume', 'POST');
  }

  reconnect() {
    return this.req<EngineState>('/ipc/reconnect', 'POST');
  }

  refreshToken() {
    return this.req<EngineState>('/ipc/refresh-token', 'POST');
  }

  logs() {
    return this.req<{ logs: LogEntry[] }>('/ipc/logs');
  }

  getUpdateConfig() {
    return this.req<ClientUpdateConfig>('/ipc/update/config');
  }

  saveUpdateConfig(cfg: ClientUpdateConfig) {
    return this.req<ClientUpdateConfig>('/ipc/update/config', 'POST', cfg);
  }

  checkUpdate(opts: ClientUpdateOptions = {}) {
    return this.req<ClientUpdateCheckResult>('/ipc/update/check', 'POST', {
      mode: 'desktop',
      ...opts,
    });
  }

  applyUpdate(opts: ClientUpdateOptions = {}) {
    return this.req<EngineState>('/ipc/update/apply', 'POST', {
      mode: 'desktop',
      ...opts,
    });
  }

  connectWS(onMessage: (msg: { type: string; data: any }) => void): () => void {
    let closed = false;
    let ws: WebSocket | null = null;
    let timer: number | undefined;

    const open = () => {
      if (closed) return;
      ws = new WebSocket(`ws://${this.addr}/ipc/ws?token=${encodeURIComponent(this.token)}`);
      ws.onmessage = (ev) => {
        try {
          onMessage(JSON.parse(ev.data));
        } catch {
          // ignore
        }
      };
      ws.onclose = () => {
        if (!closed) {
          timer = window.setTimeout(open, 2000);
        }
      };
    };
    open();

    return () => {
      closed = true;
      if (timer) window.clearTimeout(timer);
      ws?.close();
    };
  }
}
