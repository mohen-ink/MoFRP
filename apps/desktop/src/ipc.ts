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

export interface EngineState {
  logged_in: boolean;
  connected: boolean;
  paused: boolean;
  last_error?: string;
  session?: EngineSession;
  statuses: TunnelRuntimeStatus[];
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
      throw new Error(data?.error || `IPC HTTP ${resp.status}`);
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

  logs() {
    return this.req<{ logs: LogEntry[] }>('/ipc/logs');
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
