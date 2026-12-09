import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { listen } from '@tauri-apps/api/event';
import { enable as enableAutostart, disable as disableAutostart, isEnabled as isAutostartEnabled } from '@tauri-apps/plugin-autostart';
import {
  Plus,
  Pause,
  Play,
  LogOut,
  Moon,
  Sun,
  Terminal,
  Copy,
  Check,
  Pencil,
  Trash2,
  RefreshCw,
  ChevronDown,
  ChevronUp,
  Power,
  X,
} from 'lucide-react';
import {
  ApiClient,
  copyText,
  formatBytes,
  formatTunnelEndpoint,
  type Node,
  type Tunnel,
  type TunnelPayload,
  type TunnelProtocol,
} from '@mofrp/shared';
import {
  getSidecarInfo,
  SidecarIPC,
  type EngineState,
  type LogEntry,
} from './ipc';

export default function App() {
  const [dark, setDark] = useState<boolean>(() => localStorage.getItem('mofrp_theme') === 'dark');
  const [ipc, setIpc] = useState<SidecarIPC | null>(null);
  const [bootErr, setBootErr] = useState('');
  const [engine, setEngine] = useState<EngineState | null>(null);
  const [logs, setLogs] = useState<LogEntry[]>([]);
  const [logsOpen, setLogsOpen] = useState(false);
  const [autostart, setAutostart] = useState(false);

  // Login form state (default to one-click launch code)
  const [loginMode, setLoginMode] = useState<'code' | 'password'>('code');
  const [launchCode, setLaunchCode] = useState('');
  const [masterUrl, setMasterUrl] = useState(
    () => localStorage.getItem('mofrp_last_master') || 'http://127.0.0.1:7500'
  );
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [deviceName, setDeviceName] = useState('');
  const [loginErr, setLoginErr] = useState('');
  const [loggingIn, setLoggingIn] = useState(false);

  // Tunnel & Node state fetched from Master API
  const [nodes, setNodes] = useState<Node[]>([]);
  const [tunnels, setTunnels] = useState<Tunnel[]>([]);
  const [copiedId, setCopiedId] = useState<number | null>(null);

  // Modal state
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<Tunnel | null>(null);
  const [formErr, setFormErr] = useState('');
  const [saving, setSaving] = useState(false);
  const [form, setForm] = useState<TunnelPayload>({
    node_id: 0,
    name: '',
    protocol: 'tcp',
    local_ip: '127.0.0.1',
    local_port: 8080,
    remote_port: 0,
    subdomain: '',
    bandwidth_limit_mbps: 0,
    enabled: true,
  });

  const logsEndRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    document.documentElement.classList.toggle('dark', dark);
    localStorage.setItem('mofrp_theme', dark ? 'dark' : 'light');
  }, [dark]);

  // Initialize Sidecar IPC & autostart state
  useEffect(() => {
    getSidecarInfo().then((info) => {
      if (info.error || !info.addr) {
        setBootErr(info.error || '无法连接本地客户端核心');
        return;
      }
      setIpc(new SidecarIPC(info.addr, info.token));
    });
    isAutostartEnabled()
      .then(setAutostart)
      .catch(() => {});
  }, []);

  // Subscribe to Sidecar WS for live engine state & rolling logs
  useEffect(() => {
    if (!ipc) return;
    ipc.status().then(setEngine).catch(() => {});
    const unsub = ipc.connectWS((msg) => {
      if (msg.type === 'state') {
        setEngine(msg.data as EngineState);
      } else if (msg.type === 'logs_init') {
        setLogs(Array.isArray(msg.data) ? msg.data : []);
      } else if (msg.type === 'log') {
        setLogs((prev) => [...prev.slice(-399), msg.data as LogEntry]);
      }
    });
    return unsub;
  }, [ipc]);

  // Listen to native Rust tray menu actions (pause / resume)
  useEffect(() => {
    if (!ipc) return;
    let unlisten: (() => void) | undefined;
    listen<string>('tray-action', (ev) => {
      if (ev.payload === 'pause') {
        ipc.pause().then(setEngine).catch(() => {});
      } else if (ev.payload === 'resume') {
        ipc.resume().then(setEngine).catch(() => {});
      }
    })
      .then((fn) => {
        unlisten = fn;
      })
      .catch(() => {});
    return () => {
      unlisten?.();
    };
  }, [ipc]);

  useEffect(() => {
    if (logsOpen) {
      logsEndRef.current?.scrollIntoView({ behavior: 'smooth' });
    }
  }, [logs, logsOpen]);

  const masterApi = useMemo(() => {
    if (!engine?.session) return null;
    const base = engine.session.master_url;
    const jwt = engine.session.jwt_token;
    return new ApiClient(
      () => base,
      () => jwt
    );
  }, [engine?.session?.master_url, engine?.session?.jwt_token]);

  const loadMasterData = useCallback(async () => {
    if (!masterApi || !engine?.session) return;
    try {
      const [nRes, tRes] = await Promise.all([
        masterApi.listNodes(),
        masterApi.listTunnels({ mine: true }),
      ]);
      setNodes(nRes.nodes || []);
      setTunnels(tRes.tunnels || []);
    } catch {
      // ignore transient network errors
    }
  }, [masterApi, engine?.session]);

  useEffect(() => {
    if (engine?.logged_in) {
      loadMasterData();
      const id = window.setInterval(loadMasterData, 8000);
      return () => window.clearInterval(id);
    }
  }, [engine?.logged_in, loadMasterData]);

  const handleLogin = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!ipc) return;
    setLoginErr('');
    setLoggingIn(true);
    try {
      if (loginMode === 'code') {
        const code = launchCode.trim();
        if (!code) {
          setLoginErr('请粘贴一键启动码');
          return;
        }
        const st = await ipc.login({
          launch_code: code,
          device_name: deviceName.trim() || undefined,
        });
        if (st.session?.master_url) {
          localStorage.setItem('mofrp_last_master', st.session.master_url);
        }
        setEngine(st);
        setLaunchCode('');
      } else {
        localStorage.setItem('mofrp_last_master', masterUrl.trim());
        const st = await ipc.login({
          master_url: masterUrl.trim(),
          username: username.trim(),
          password,
          device_name: deviceName.trim() || undefined,
        });
        setEngine(st);
        setPassword('');
      }
    } catch (e: any) {
      setLoginErr(e?.message || '登录失败');
    } finally {
      setLoggingIn(false);
    }
  };

  const handleToggleAutostart = async () => {
    try {
      if (autostart) {
        await disableAutostart();
        setAutostart(false);
      } else {
        await enableAutostart();
        setAutostart(true);
      }
    } catch {
      // ignore outside Tauri
    }
  };

  const openCreate = () => {
    if (!engine?.session) return;
    setEditing(null);
    setFormErr('');
    setForm({
      node_id: nodes[0]?.id || 0,
      name: '',
      protocol: 'tcp',
      local_ip: '127.0.0.1',
      local_port: 8080,
      remote_port: 0,
      subdomain: '',
      bandwidth_limit_mbps: 0,
      enabled: true,
    });
    setModalOpen(true);
  };

  const openEdit = (t: Tunnel) => {
    setEditing(t);
    setFormErr('');
    setForm({
      node_id: t.node_id,
      name: t.name,
      protocol: t.protocol,
      local_ip: t.local_ip,
      local_port: t.local_port,
      remote_port: t.remote_port,
      subdomain: t.subdomain,
      bandwidth_limit_mbps: t.bandwidth_limit_mbps,
      enabled: t.enabled,
    });
    setModalOpen(true);
  };

  const handleSaveTunnel = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!masterApi) return;
    setFormErr('');
    setSaving(true);
    try {
      if (editing) {
        await masterApi.updateTunnel(editing.id, form);
      } else {
        await masterApi.createTunnel(form);
      }
      setModalOpen(false);
      await loadMasterData();
    } catch (e: any) {
      setFormErr(e?.message || '保存失败');
    } finally {
      setSaving(false);
    }
  };

  const copyEndpoint = async (t: Tunnel) => {
    const ep = formatTunnelEndpoint(t);
    const ok = await copyText(ep);
    if (ok) {
      setCopiedId(t.id);
      setTimeout(() => setCopiedId(null), 1500);
    }
  };

  if (bootErr) {
    return (
      <div className="h-screen flex items-center justify-center p-6 bg-[var(--bg-canvas)]">
        <div className="max-w-sm text-center space-y-2">
          <div className="text-sm font-semibold text-[var(--status-err)]">核心引擎初始化失败</div>
          <p className="text-xs text-[var(--text-secondary)] font-mono-num">{bootErr}</p>
        </div>
      </div>
    );
  }

  if (!engine) {
    return (
      <div className="h-screen flex items-center justify-center text-xs text-[var(--text-muted)] bg-[var(--bg-canvas)]">
        正在启动内存隧道引擎...
      </div>
    );
  }

  // --- Login View ---
  if (!engine.logged_in || !engine.session) {
    return (
      <div className="h-screen flex flex-col items-center justify-center p-6 bg-[var(--bg-canvas)] relative">
        <button
          onClick={() => setDark((d) => !d)}
          className="fixed top-4 right-4 p-2 rounded-lg text-[var(--text-secondary)] hover:bg-[var(--bg-subtle)] cursor-pointer"
          title="切换主题"
        >
          {dark ? <Sun className="w-4 h-4" /> : <Moon className="w-4 h-4" />}
        </button>

        <div className="w-full max-w-[360px] space-y-5">
          <div className="text-center space-y-1">
            <div className="inline-flex items-center justify-center w-9 h-9 rounded-xl bg-[var(--accent-primary)] text-[var(--accent-primary-fg)] font-mono-num text-xs font-semibold">
              MF
            </div>
            <h1 className="text-base font-semibold tracking-tight">MoFRP 桌面客户端</h1>
            <p className="text-xs text-[var(--text-secondary)]">纯内存运行 · 零本地隧道配置文件</p>
          </div>

          <form
            onSubmit={handleLogin}
            className="p-5 rounded-xl bg-[var(--bg-surface)] border border-[var(--border-subtle)] space-y-3.5"
          >
            {loginMode === 'code' ? (
              <>
                <Field label="一键启动码">
                  <textarea
                    rows={3}
                    value={launchCode}
                    onChange={(e) => setLaunchCode(e.target.value)}
                    placeholder="粘贴 Master 账户列表生成的一键启动码（mofrp1_...）"
                    className="w-full p-2.5 rounded-lg text-xs font-mono-num bg-[var(--bg-surface)] border border-[var(--border-subtle)] focus:outline-none focus:border-[var(--text-primary)] resize-none break-all"
                    required
                  />
                </Field>
                <Field label="设备名称（可选）">
                  <input
                    value={deviceName}
                    onChange={(e) => setDeviceName(e.target.value)}
                    placeholder="默认使用当前计算机名"
                    className="w-full h-9 px-3 rounded-lg text-xs bg-[var(--bg-surface)] border border-[var(--border-subtle)] focus:outline-none focus:border-[var(--text-primary)]"
                  />
                </Field>
              </>
            ) : (
              <>
                <Field label="管理服务器地址">
                  <input
                    value={masterUrl}
                    onChange={(e) => setMasterUrl(e.target.value)}
                    placeholder="https://frp.example.com"
                    className="w-full h-9 px-3 rounded-lg text-xs font-mono-num bg-[var(--bg-surface)] border border-[var(--border-subtle)] focus:outline-none focus:border-[var(--text-primary)]"
                    required
                  />
                </Field>
                <Field label="账号">
                  <input
                    value={username}
                    onChange={(e) => setUsername(e.target.value)}
                    placeholder="输入用户名"
                    className="w-full h-9 px-3 rounded-lg text-xs bg-[var(--bg-surface)] border border-[var(--border-subtle)] focus:outline-none focus:border-[var(--text-primary)]"
                    required
                  />
                </Field>
                <Field label="密码">
                  <input
                    type="password"
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                    placeholder="输入密码"
                    className="w-full h-9 px-3 rounded-lg text-xs bg-[var(--bg-surface)] border border-[var(--border-subtle)] focus:outline-none focus:border-[var(--text-primary)]"
                    required
                  />
                </Field>
                <Field label="设备名称（可选）">
                  <input
                    value={deviceName}
                    onChange={(e) => setDeviceName(e.target.value)}
                    placeholder="默认使用当前计算机名"
                    className="w-full h-9 px-3 rounded-lg text-xs bg-[var(--bg-surface)] border border-[var(--border-subtle)] focus:outline-none focus:border-[var(--text-primary)]"
                  />
                </Field>
              </>
            )}

            {loginErr && (
              <div className="px-3 py-2 rounded-lg text-xs bg-[var(--status-err-bg)] text-[var(--status-err)]">
                {loginErr}
              </div>
            )}

            <button
              type="submit"
              disabled={loggingIn}
              className="w-full h-9 rounded-lg text-xs font-medium bg-[var(--accent-primary)] text-[var(--accent-primary-fg)] hover:bg-[var(--accent-primary-hover)] transition-colors cursor-pointer disabled:opacity-50"
            >
              {loggingIn
                ? '登录并连接中...'
                : loginMode === 'code'
                ? '一键登录'
                : '登录'}
            </button>

            <div className="pt-1 text-center">
              <button
                type="button"
                onClick={() => {
                  setLoginErr('');
                  setLoginMode(loginMode === 'code' ? 'password' : 'code');
                }}
                className="text-[11px] text-[var(--text-secondary)] hover:text-[var(--text-primary)] underline underline-offset-2 cursor-pointer"
              >
                {loginMode === 'code'
                  ? '更多登录方式（服务器 / 账号密码）'
                  : '返回一键启动码登录'}
              </button>
            </div>
          </form>
        </div>
      </div>
    );
  }

  // --- Main Compact Desktop Console ---
  const runtimeStatusMap = new Map(engine.statuses.map((s) => [s.tunnel_id, s]));
  const selectedNode = nodes.find((n) => n.id === Number(form.node_id));
  const isWebProto = form.protocol === 'http' || form.protocol === 'https';

  return (
    <div className="h-screen flex flex-col bg-[var(--bg-canvas)] text-[var(--text-primary)] overflow-hidden">
      {/* Top Status Bar */}
      <header className="shrink-0 h-14 px-4 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] flex items-center justify-between gap-3">
        <div className="flex items-center gap-3 min-w-0">
          <div className="w-7 h-7 rounded-lg bg-[var(--accent-primary)] text-[var(--accent-primary-fg)] flex items-center justify-center font-mono-num text-[11px] font-semibold">
            MF
          </div>
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <span className="text-xs font-semibold truncate">{engine.session.device_name}</span>
              <span
                className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[10px] font-medium ${
                  engine.paused
                    ? 'bg-[var(--status-warn-bg)] text-[var(--status-warn)]'
                    : engine.connected
                    ? 'bg-[var(--status-ok-bg)] text-[var(--status-ok)]'
                    : 'bg-[var(--status-err-bg)] text-[var(--status-err)]'
                }`}
              >
                <span
                  className={`w-1.5 h-1.5 rounded-full ${
                    engine.paused
                      ? 'bg-[var(--status-warn)]'
                      : engine.connected
                      ? 'bg-[var(--status-ok)]'
                      : 'bg-[var(--status-err)]'
                  }`}
                />
                {engine.paused ? '已暂停' : engine.connected ? '控制面在线' : '重连中'}
              </span>
            </div>
            <div className="text-[11px] text-[var(--text-muted)] font-mono-num truncate">
              {engine.session.username} · #{engine.session.client_id} · {engine.session.master_url}
            </div>
          </div>
        </div>

        <div className="flex items-center gap-1.5">
          <button
            onClick={() =>
              (engine.paused ? ipc?.resume() : ipc?.pause())?.then(setEngine).catch(() => {})
            }
            className="inline-flex items-center gap-1.5 h-8 px-3 rounded-lg text-xs font-medium border border-[var(--border-subtle)] bg-[var(--bg-surface)] hover:bg-[var(--bg-subtle)] cursor-pointer"
          >
            {engine.paused ? <Play className="w-3.5 h-3.5" /> : <Pause className="w-3.5 h-3.5" />}
            {engine.paused ? '恢复' : '暂停'}
          </button>

          <button
            onClick={handleToggleAutostart}
            title={autostart ? '已开启登录自启' : '点击开启登录自启（免 UAC）'}
            className={`inline-flex items-center gap-1 h-8 px-2.5 rounded-lg text-xs border transition-colors cursor-pointer ${
              autostart
                ? 'border-[var(--status-ok)]/40 bg-[var(--status-ok-bg)] text-[var(--status-ok)]'
                : 'border-[var(--border-subtle)] text-[var(--text-secondary)] hover:bg-[var(--bg-subtle)]'
            }`}
          >
            <Power className="w-3.5 h-3.5" />
            <span>自启</span>
          </button>

          <button
            onClick={() => setDark((d) => !d)}
            className="h-8 w-8 inline-flex items-center justify-center rounded-lg text-[var(--text-secondary)] hover:bg-[var(--bg-subtle)] cursor-pointer"
            title="浅/深色主题"
          >
            {dark ? <Sun className="w-3.5 h-3.5" /> : <Moon className="w-3.5 h-3.5" />}
          </button>

          <button
            onClick={() => {
              if (confirm('退出当前账号并断开本机全部隧道？')) {
                ipc?.logout().then(setEngine).catch(() => {});
              }
            }}
            className="h-8 w-8 inline-flex items-center justify-center rounded-lg text-[var(--text-secondary)] hover:bg-[var(--bg-subtle)] cursor-pointer"
            title="退出登录"
          >
            <LogOut className="w-3.5 h-3.5" />
          </button>
        </div>
      </header>

      {/* Toolbar */}
      <div className="shrink-0 px-4 py-3 flex items-center justify-between gap-2">
        <div className="text-xs text-[var(--text-secondary)]">
          账号隧道 <span className="font-mono-num font-medium text-[var(--text-primary)]">{tunnels.length}</span> 条 · 可用节点{' '}
          <span className="font-mono-num font-medium text-[var(--text-primary)]">
            {nodes.filter((n) => n.status === 'online').length}/{nodes.length}
          </span>
        </div>
        <div className="flex items-center gap-2">
          <button
            onClick={loadMasterData}
            className="inline-flex items-center gap-1 h-8 px-2.5 rounded-lg text-xs border border-[var(--border-subtle)] bg-[var(--bg-surface)] hover:bg-[var(--bg-subtle)] cursor-pointer"
          >
            <RefreshCw className="w-3.5 h-3.5" />
            刷新
          </button>
          <button
            onClick={openCreate}
            disabled={nodes.length === 0}
            className="inline-flex items-center gap-1 h-8 px-3 rounded-lg text-xs font-medium bg-[var(--accent-primary)] text-[var(--accent-primary-fg)] hover:bg-[var(--accent-primary-hover)] cursor-pointer disabled:opacity-45"
          >
            <Plus className="w-3.5 h-3.5" />
            新建隧道
          </button>
        </div>
      </div>

      {/* Tunnels List */}
      <div className="flex-1 overflow-y-auto px-4 pb-4 space-y-2.5">
        {tunnels.length === 0 ? (
          <div className="py-16 text-center rounded-xl border border-dashed border-[var(--border-strong)] bg-[var(--bg-surface)]">
            <p className="text-sm font-medium">暂无账号隧道</p>
            <p className="text-xs text-[var(--text-muted)] mt-1">
              点击右上角「新建隧道」或在 Web 控制台添加映射，改动实时热更新生效
            </p>
          </div>
        ) : (
          tunnels.map((t) => {
            const rt = runtimeStatusMap.get(t.id);
            const liveStatus = !t.enabled || engine.paused ? 'stopped' : rt?.status || t.run_status;
            const liveErr = rt?.error || t.last_error;
            const ep = formatTunnelEndpoint(t);

            const statusBadge =
              liveStatus === 'running'
                ? { cls: 'bg-[var(--status-ok-bg)] text-[var(--status-ok)]', label: '运行中' }
                : liveStatus === 'connecting'
                ? { cls: 'bg-[var(--status-warn-bg)] text-[var(--status-warn)]', label: '连接中' }
                : liveStatus === 'error'
                ? { cls: 'bg-[var(--status-err-bg)] text-[var(--status-err)]', label: '异常' }
                : { cls: 'bg-[var(--status-muted-bg)] text-[var(--status-muted)]', label: '已停止' };

            return (
              <div
                key={t.id}
                className="p-3.5 rounded-xl bg-[var(--bg-surface)] border border-[var(--border-subtle)] flex items-center justify-between gap-3 hover:border-[var(--border-strong)] transition-colors"
              >
                <div className="min-w-0 space-y-1">
                  <div className="flex items-center gap-2 flex-wrap">
                    <span className="font-mono-num uppercase text-[10px] font-semibold px-1.5 py-0.5 rounded bg-[var(--bg-subtle)] border border-[var(--border-subtle)]">
                      {t.protocol}
                    </span>
                    <span className="text-[13px] font-medium truncate">{t.name}</span>
                    <span className={`px-2 py-0.5 rounded-full text-[10px] font-medium ${statusBadge.cls}`}>
                      {statusBadge.label}
                    </span>
                    <span className="text-[11px] text-[var(--text-muted)]">
                      节点：{t.node?.name || `#${t.node_id}`}
                    </span>
                  </div>

                  <div className="flex items-center gap-2 text-xs font-mono-num text-[var(--text-secondary)] flex-wrap">
                    <span>
                      {t.local_ip}:{t.local_port}
                    </span>
                    <span className="text-[var(--text-muted)]">→</span>
                    <span className="text-[var(--text-primary)]">{ep}</span>
                    <button
                      onClick={() => copyEndpoint(t)}
                      className="p-0.5 rounded hover:bg-[var(--bg-subtle)] text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
                      title="复制公网入口"
                    >
                      {copiedId === t.id ? (
                        <Check className="w-3.5 h-3.5 text-[var(--status-ok)]" />
                      ) : (
                        <Copy className="w-3.5 h-3.5" />
                      )}
                    </button>
                    <span className="text-[11px] text-[var(--text-muted)]">
                      · {formatBytes(t.traffic_in_bytes + t.traffic_out_bytes)}
                    </span>
                  </div>

                  {liveErr && (
                    <div className="text-[11px] text-[var(--status-err)] truncate" title={liveErr}>
                      {liveErr}
                    </div>
                  )}
                </div>

                <div className="shrink-0 flex items-center gap-1.5">
                  <button
                    type="button"
                    role="switch"
                    aria-checked={t.enabled}
                    onClick={async () => {
                      await masterApi?.toggleTunnel(t.id);
                      await loadMasterData();
                    }}
                    className={`relative inline-flex h-5 w-9 items-center rounded-full transition-colors cursor-pointer ${
                      t.enabled ? 'bg-[var(--status-ok)]' : 'bg-[var(--border-strong)]'
                    }`}
                  >
                    <span
                      className={`inline-block h-3.5 w-3.5 transform rounded-full bg-white transition-transform ${
                        t.enabled ? 'translate-x-4.5' : 'translate-x-1'
                      }`}
                    />
                  </button>
                  <button
                    onClick={() => openEdit(t)}
                    className="h-7 w-7 inline-flex items-center justify-center rounded-lg text-[var(--text-secondary)] hover:bg-[var(--bg-subtle)] cursor-pointer"
                    title="编辑"
                  >
                    <Pencil className="w-3.5 h-3.5" />
                  </button>
                  <button
                    onClick={async () => {
                      if (!confirm(`确定删除隧道「${t.name}」吗？`)) return;
                      await masterApi?.deleteTunnel(t.id);
                      await loadMasterData();
                    }}
                    className="h-7 w-7 inline-flex items-center justify-center rounded-lg text-[var(--status-err)] hover:bg-[var(--status-err-bg)] cursor-pointer"
                    title="删除"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
            );
          })
        )}
      </div>

      {/* Collapsible Live Log Drawer */}
      <div className="shrink-0 border-t border-[var(--border-subtle)] bg-[var(--bg-surface)]">
        <button
          onClick={() => setLogsOpen((v) => !v)}
          className="w-full h-9 px-4 flex items-center justify-between text-xs text-[var(--text-secondary)] hover:text-[var(--text-primary)] cursor-pointer"
        >
          <span className="inline-flex items-center gap-1.5">
            <Terminal className="w-3.5 h-3.5" />
            <span>实时运行日志</span>
            <span className="font-mono-num text-[11px] text-[var(--text-muted)]">({logs.length})</span>
          </span>
          {logsOpen ? <ChevronDown className="w-3.5 h-3.5" /> : <ChevronUp className="w-3.5 h-3.5" />}
        </button>

        {logsOpen && (
          <div className="h-44 overflow-y-auto px-4 pb-3 pt-1 border-t border-[var(--border-subtle)] bg-[var(--bg-canvas)] font-mono-num text-[11px] space-y-1">
            {logs.length === 0 ? (
              <div className="text-[var(--text-muted)]">暂无日志</div>
            ) : (
              logs.map((l, idx) => (
                <div key={idx} className="flex gap-2 leading-relaxed">
                  <span className="text-[var(--text-muted)] shrink-0">{l.time}</span>
                  <span
                    className={`uppercase shrink-0 w-10 ${
                      l.level === 'error'
                        ? 'text-[var(--status-err)]'
                        : l.level === 'warn'
                        ? 'text-[var(--status-warn)]'
                        : 'text-[var(--status-ok)]'
                    }`}
                  >
                    {l.level}
                  </span>
                  <span className="text-[var(--text-primary)] break-all">{l.message}</span>
                </div>
              ))
            )}
            <div ref={logsEndRef} />
          </div>
        )}
      </div>

      {/* Create / Edit Tunnel Modal */}
      {modalOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/35 backdrop-blur-[2px]">
          <div className="w-full max-w-md rounded-xl bg-[var(--bg-surface)] border border-[var(--border-subtle)] overflow-hidden shadow-lg">
            <div className="flex items-center justify-between px-4 py-3 border-b border-[var(--border-subtle)]">
              <span className="text-xs font-semibold">
                {editing ? `编辑隧道 · ${editing.name}` : '新建隧道'}
              </span>
              <button
                onClick={() => setModalOpen(false)}
                className="p-1 rounded hover:bg-[var(--bg-subtle)] cursor-pointer"
              >
                <X className="w-3.5 h-3.5" />
              </button>
            </div>

            <form onSubmit={handleSaveTunnel} className="p-4 space-y-3">
              <div className="grid grid-cols-2 gap-3">
                <Field label="隧道名称">
                  <input
                    value={form.name}
                    onChange={(e) => setForm({ ...form, name: e.target.value })}
                    placeholder="如：本地 API"
                    className="w-full h-8 px-2.5 rounded-lg text-xs bg-[var(--bg-surface)] border border-[var(--border-subtle)] focus:outline-none focus:border-[var(--text-primary)]"
                    required
                  />
                </Field>
                <Field label="协议">
                  <select
                    value={form.protocol}
                    onChange={(e) => setForm({ ...form, protocol: e.target.value as TunnelProtocol })}
                    className="w-full h-8 px-2.5 rounded-lg text-xs bg-[var(--bg-surface)] border border-[var(--border-subtle)] focus:outline-none focus:border-[var(--text-primary)]"
                  >
                    <option value="tcp">TCP</option>
                    <option value="udp">UDP</option>
                    <option value="http">HTTP (泛子域名)</option>
                    <option value="https">HTTPS (泛子域名)</option>
                  </select>
                </Field>
              </div>

              <Field label="目标节点">
                <select
                  value={form.node_id}
                  onChange={(e) => setForm({ ...form, node_id: Number(e.target.value) })}
                  className="w-full h-8 px-2.5 rounded-lg text-xs bg-[var(--bg-surface)] border border-[var(--border-subtle)] focus:outline-none focus:border-[var(--text-primary)]"
                  required
                >
                  {nodes.map((n) => (
                    <option key={n.id} value={n.id}>
                      {n.name} ({n.status === 'online' ? '在线' : '离线'})
                    </option>
                  ))}
                </select>
              </Field>

              <div className="grid grid-cols-2 gap-3">
                <Field label="本地 IP">
                  <input
                    value={form.local_ip}
                    onChange={(e) => setForm({ ...form, local_ip: e.target.value })}
                    className="w-full h-8 px-2.5 rounded-lg text-xs font-mono-num bg-[var(--bg-surface)] border border-[var(--border-subtle)]"
                    required
                  />
                </Field>
                <Field label="本地端口">
                  <input
                    type="number"
                    min={1}
                    max={65535}
                    value={form.local_port}
                    onChange={(e) => setForm({ ...form, local_port: Number(e.target.value) })}
                    className="w-full h-8 px-2.5 rounded-lg text-xs font-mono-num bg-[var(--bg-surface)] border border-[var(--border-subtle)]"
                    required
                  />
                </Field>
              </div>

              {!isWebProto ? (
                <Field label={`远程端口 (0=自动分配 · 允许 ${selectedNode?.allow_ports || '—'})`}>
                  <input
                    type="number"
                    min={0}
                    max={65535}
                    value={form.remote_port}
                    onChange={(e) => setForm({ ...form, remote_port: Number(e.target.value) })}
                    className="w-full h-8 px-2.5 rounded-lg text-xs font-mono-num bg-[var(--bg-surface)] border border-[var(--border-subtle)]"
                  />
                </Field>
              ) : (
                <Field
                  label={`泛子域名前缀 (${form.subdomain || '<prefix>'}.${selectedNode?.subdomain_host || '未配置'})`}
                >
                  <input
                    value={form.subdomain}
                    onChange={(e) => setForm({ ...form, subdomain: e.target.value.toLowerCase() })}
                    placeholder="demo-app"
                    className="w-full h-8 px-2.5 rounded-lg text-xs font-mono-num bg-[var(--bg-surface)] border border-[var(--border-subtle)]"
                    required
                  />
                </Field>
              )}

              {formErr && (
                <div className="px-3 py-2 rounded-lg text-xs bg-[var(--status-err-bg)] text-[var(--status-err)]">
                  {formErr}
                </div>
              )}

              <div className="flex justify-end gap-2 pt-2">
                <button
                  type="button"
                  onClick={() => setModalOpen(false)}
                  className="h-8 px-3 rounded-lg text-xs border border-[var(--border-subtle)] hover:bg-[var(--bg-subtle)] cursor-pointer"
                >
                  取消
                </button>
                <button
                  type="submit"
                  disabled={saving}
                  className="h-8 px-3.5 rounded-lg text-xs font-medium bg-[var(--accent-primary)] text-[var(--accent-primary-fg)] hover:bg-[var(--accent-primary-hover)] cursor-pointer"
                >
                  {saving ? '保存中...' : '保存并立即生效'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}

function Field({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <label className="block space-y-1">
      <span className="block text-[11px] font-medium text-[var(--text-secondary)]">{label}</span>
      {children}
    </label>
  );
}
