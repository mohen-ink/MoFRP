import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { listen } from '@tauri-apps/api/event';
import { isTauri } from '@tauri-apps/api/core';
import { getCurrentWindow } from '@tauri-apps/api/window';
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
  Minus,
  Square,
  ArrowUpCircle,
  Download,
  CheckCircle2,
  AlertCircle,
  AlertTriangle,
  Activity,
  Server,
  ArrowDownUp,
  Cable,
  HardDrive,
  Layers,
  Gauge,
} from 'lucide-react';
import {
  ApiClient,
  copyText,
  formatBytes,
  formatTunnelEndpoint,
  type Node,
  type Tunnel,
  type TunnelCheckResult,
  type TunnelPayload,
  type TunnelProtocol,
  type User,
} from '@mofrp/shared';
import {
  getSidecarInfo,
  IPCRequestError,
  launchInstallerAndQuit,
  SidecarIPC,
  type ClientUpdateCheckResult,
  type ClientUpdateConfig,
  type EngineState,
  type LogEntry,
} from './ipc';

const inputCls =
  'w-full h-8 px-2.5 rounded-lg text-xs bg-[var(--bg-surface)] border border-[var(--border-subtle)] transition-colors placeholder:text-[var(--text-muted)] focus:outline-none focus:border-[var(--border-strong)]';

const inputMonoCls = `${inputCls} font-mono-num`;

export default function App() {
  const [dark, setDark] = useState<boolean>(() => localStorage.getItem('mofrp_theme') === 'dark');
  const [ipc, setIpc] = useState<SidecarIPC | null>(null);
  const [bootErr, setBootErr] = useState('');
  const [engine, setEngine] = useState<EngineState | null>(null);
  const [logs, setLogs] = useState<LogEntry[]>([]);
  const [logsOpen, setLogsOpen] = useState(false);
  const [autostart, setAutostart] = useState(false);

  // Client self-update state (from GitHub Releases, with mirror & proxy support)
  const [updateModalOpen, setUpdateModalOpen] = useState(false);
  const [updateCfg, setUpdateCfg] = useState<ClientUpdateConfig>({
    github_repo: 'mohen-ink/MoFRP',
    use_github_mirror: true,
    github_mirror: 'https://ghfast.top/',
    proxy_url: '',
  });
  const [updateCheck, setUpdateCheck] = useState<ClientUpdateCheckResult | null>(null);
  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const [savingUpdateCfg, setSavingUpdateCfg] = useState(false);
  const [launchingInstaller, setLaunchingInstaller] = useState(false);
  const [updateBanner, setUpdateBanner] = useState<{ type: 'ok' | 'err'; text: string } | null>(null);
  const autoLaunchInstallerRef = useRef(false);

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

  // Tunnel, Node & Account Quota state fetched from Master API
  const [nodes, setNodes] = useState<Node[]>([]);
  const [tunnels, setTunnels] = useState<Tunnel[]>([]);
  const [accountUser, setAccountUser] = useState<User | null>(null);
  const [masterLoaded, setMasterLoaded] = useState(false);
  const [masterErr, setMasterErr] = useState<{ message: string; needRelogin?: boolean } | null>(null);
  const [reconnecting, setReconnecting] = useState(false);
  const [copiedId, setCopiedId] = useState<number | null>(null);
  const latestJwtRef = useRef<string | null>(null);
  const refreshPromiseRef = useRef<Promise<string | null> | null>(null);

  // Modal state
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<Tunnel | null>(null);
  const [formErr, setFormErr] = useState('');
  const [saving, setSaving] = useState(false);
  const [checkRes, setCheckRes] = useState<TunnelCheckResult | null>(null);
  const [checkingTarget, setCheckingTarget] = useState(false);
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
    ipc
      .getUpdateConfig()
      .then((cfg) => {
        setUpdateCfg(cfg);
        return ipc.checkUpdate({
          use_github_mirror: cfg.use_github_mirror,
          github_mirror: cfg.github_mirror,
          proxy_url: cfg.proxy_url,
          github_repo: cfg.github_repo,
        });
      })
      .then((res) => {
        if (res) setUpdateCheck(res);
      })
      .catch(() => {
        // silent background check failure on startup
      });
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

  // Auto-launch verified installer once background download finishes
  useEffect(() => {
    const upd = engine?.update;
    if (
      autoLaunchInstallerRef.current &&
      upd?.stage === 'ready' &&
      upd.installer_path &&
      !launchingInstaller
    ) {
      autoLaunchInstallerRef.current = false;
      setLaunchingInstaller(true);
      launchInstallerAndQuit(upd.installer_path).catch((e: any) => {
        setLaunchingInstaller(false);
        setUpdateBanner({
          type: 'err',
          text: `安装包已就绪，但自动启动失败：${e?.message || String(e)}（可手动点击运行）`,
        });
      });
    }
  }, [engine?.update, launchingInstaller]);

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

  latestJwtRef.current = engine?.session?.jwt_token || null;

  const masterApi = useMemo(() => {
    const base = engine?.session?.master_url;
    if (!base) return null;
    return new ApiClient(
      () => base,
      () => latestJwtRef.current,
      undefined,
      async () => {
        if (!ipc) return null;
        if (!refreshPromiseRef.current) {
          refreshPromiseRef.current = ipc
            .refreshToken()
            .then((st) => {
              setEngine(st);
              const nextJwt = st.session?.jwt_token || null;
              latestJwtRef.current = nextJwt;
              return nextJwt;
            })
            .catch((err) => {
              if (err instanceof IPCRequestError && err.code === 'unsupported') {
                const e = new Error('登录凭证已过期，且当前 Master 版本暂不支持自动续签，请退出后重新登录或升级 Master') as Error & {
                  needRelogin?: boolean;
                };
                e.needRelogin = true;
                throw e;
              }
              if (err instanceof IPCRequestError && err.code === 'revoked') {
                const e = new Error('设备会话已失效或账号已被禁用，请重新登录') as Error & {
                  needRelogin?: boolean;
                };
                e.needRelogin = true;
                throw e;
              }
              throw err;
            })
            .finally(() => {
              refreshPromiseRef.current = null;
            });
        }
        return refreshPromiseRef.current;
      }
    );
  }, [engine?.session?.master_url, ipc]);

  const loadMasterData = useCallback(async () => {
    if (!masterApi || !engine?.logged_in) return;
    try {
      const [nRes, tRes, meRes] = await Promise.all([
        masterApi.listNodes(),
        masterApi.listTunnels({ mine: true }),
        masterApi.me(),
      ]);
      setNodes(nRes.nodes || []);
      setTunnels(tRes.tunnels || []);
      setAccountUser(meRes.user || null);
      setMasterErr(null);
      setMasterLoaded(true);
    } catch (e: any) {
      const status = typeof e?.status === 'number' ? e.status : 0;
      const needRelogin = Boolean(e?.needRelogin) || status === 401;
      const msg =
        e?.message ||
        (status === 401 ? '登录凭证已过期，请退出后重新登录' : '无法连接到 Master 接口');
      setMasterErr({ message: msg, needRelogin });
      setMasterLoaded(true);
    }
  }, [masterApi, engine?.logged_in]);

  useEffect(() => {
    if (engine?.logged_in) {
      loadMasterData();
      const id = window.setInterval(loadMasterData, 8000);
      return () => window.clearInterval(id);
    }
    setNodes([]);
    setTunnels([]);
    setAccountUser(null);
    setMasterErr(null);
    setMasterLoaded(false);
  }, [engine?.logged_in, engine?.session?.jwt_token, loadMasterData]);

  const handleReconnect = async () => {
    if (!ipc || reconnecting) return;
    setReconnecting(true);
    try {
      const st = await ipc.reconnect();
      setEngine(st);
    } catch {
      // ignore
    } finally {
      setReconnecting(false);
    }
  };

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
    setCheckRes(null);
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
    setCheckRes(null);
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

  useEffect(() => {
    if (!modalOpen || !masterApi || !form.node_id) {
      setCheckRes(null);
      return;
    }
    let cancelled = false;
    setCheckingTarget(true);
    const timer = window.setTimeout(async () => {
      try {
        const res = await masterApi.checkTunnelTarget({
          node_id: Number(form.node_id),
          protocol: form.protocol,
          remote_port: Number(form.remote_port) || 0,
          subdomain: form.subdomain,
          exclude_id: editing?.id,
        });
        if (!cancelled) {
          setCheckRes(res);
        }
      } catch (e: any) {
        if (!cancelled) {
          setCheckRes({
            valid: false,
            message: e?.message || '校验请求失败',
            auto_https: false,
          });
        }
      } finally {
        if (!cancelled) {
          setCheckingTarget(false);
        }
      }
    }, 220);

    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [modalOpen, masterApi, form.node_id, form.protocol, form.remote_port, form.subdomain, editing?.id]);

  const handleSaveTunnel = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!masterApi) return;
    if (checkRes && !checkRes.valid) {
      setFormErr(checkRes.message);
      return;
    }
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

  const handleSaveUpdateCfg = async () => {
    if (!ipc) return;
    setSavingUpdateCfg(true);
    setUpdateBanner(null);
    try {
      const saved = await ipc.saveUpdateConfig(updateCfg);
      setUpdateCfg(saved);
      setUpdateBanner({ type: 'ok', text: '客户端更新源与代理配置已保存' });
    } catch (e: any) {
      setUpdateBanner({ type: 'err', text: `保存配置失败：${e?.message || '未知错误'}` });
    } finally {
      setSavingUpdateCfg(false);
    }
  };

  const handleCheckClientUpdate = async () => {
    if (!ipc) return;
    setCheckingUpdate(true);
    setUpdateBanner(null);
    try {
      const res = await ipc.checkUpdate({
        github_repo: updateCfg.github_repo,
        use_github_mirror: updateCfg.use_github_mirror,
        github_mirror: updateCfg.github_mirror,
        proxy_url: updateCfg.proxy_url,
      });
      setUpdateCheck(res);
      if (!res.has_update) {
        setUpdateBanner({
          type: 'ok',
          text:
            res.component_changed === false
              ? `桌面端无变更：${res.latest_version} 仅更新了其他组件`
              : `当前已是最新版本 (${res.current_version})`,
        });
      }
    } catch (e: any) {
      setUpdateBanner({ type: 'err', text: `检查更新失败：${e?.message || '无法连接 GitHub'}` });
    } finally {
      setCheckingUpdate(false);
    }
  };

  const handleStartClientUpdate = async () => {
    if (!ipc) return;
    if (updateCheck && !updateCheck.has_update && updateCheck.component_changed === false) {
      setUpdateBanner({ type: 'ok', text: '本版桌面端无变更，无需更新' });
      return;
    }
    setUpdateBanner(null);
    try {
      const saved = await ipc.saveUpdateConfig(updateCfg);
      setUpdateCfg(saved);
      autoLaunchInstallerRef.current = true;
      const st = await ipc.applyUpdate({
        tag: updateCheck?.latest_version || '',
        github_repo: saved.github_repo,
        use_github_mirror: saved.use_github_mirror,
        github_mirror: saved.github_mirror,
        proxy_url: saved.proxy_url,
      });
      setEngine(st);
    } catch (e: any) {
      autoLaunchInstallerRef.current = false;
      setUpdateBanner({ type: 'err', text: `启动更新失败：${e?.message || '未知错误'}` });
    }
  };

  const handleManualLaunchInstaller = async () => {
    const path = engine?.update?.installer_path;
    if (!path) return;
    setLaunchingInstaller(true);
    setUpdateBanner(null);
    try {
      await launchInstallerAndQuit(path);
    } catch (e: any) {
      setLaunchingInstaller(false);
      setUpdateBanner({ type: 'err', text: `启动安装程序失败：${e?.message || String(e)}` });
    }
  };

  const renderUpdateModal = () => {
    if (!updateModalOpen) return null;
    const upd = engine?.update;
    const pct =
      upd && upd.total_bytes > 0
        ? Math.min(100, Math.round((upd.downloaded_bytes / upd.total_bytes) * 100))
        : 0;
    const currentVer = engine?.version || updateCheck?.current_version || '—';

    return (
      <div className="fixed inset-0 z-40 flex items-center justify-center p-4 bg-black/40 backdrop-blur-[3px] fade-in">
        <div className="w-full max-w-md rounded-2xl bg-[var(--bg-surface)] border border-[var(--border-subtle)] overflow-hidden shadow-2xl pop-in">
          <div className="flex items-center justify-between px-4 py-3.5 border-b border-[var(--border-subtle)]">
            <div className="flex items-center gap-2.5">
              <div className="w-7 h-7 rounded-lg bg-[var(--bg-subtle)] flex items-center justify-center text-[var(--text-secondary)]">
                <ArrowUpCircle className="w-4 h-4" />
              </div>
              <span className="text-[12.5px] font-semibold tracking-tight">客户端版本更新</span>
              <span className="px-1.5 py-0.5 rounded-md font-mono-num text-[10px] bg-[var(--bg-subtle)] text-[var(--text-secondary)]">
                {currentVer}
              </span>
            </div>
            <button onClick={() => setUpdateModalOpen(false)} className="icon-btn w-7 h-7" title="关闭">
              <X className="w-3.5 h-3.5" />
            </button>
          </div>

          <div className="p-4 space-y-3.5 max-h-[76vh] overflow-y-auto scroll-area">
            {/* Release check result summary */}
            <div className="p-3 rounded-xl bg-[var(--bg-subtle)]/70 border border-[var(--border-subtle)] space-y-1.5 text-xs">
              <div className="flex items-center justify-between gap-2">
                <span className="text-[var(--text-secondary)]">
                  GitHub 最新版本：
                  <span className="font-mono-num font-semibold text-[var(--text-primary)] ml-1">
                    {updateCheck?.latest_version || '未检查'}
                  </span>
                </span>
                {updateCheck && (
                  <span
                    className={`px-2 py-0.5 rounded-full text-[10px] font-medium ${
                      updateCheck.has_update
                        ? 'bg-[var(--status-warn-bg)] text-[var(--status-warn)]'
                        : 'bg-[var(--status-ok-bg)] text-[var(--status-ok)]'
                    }`}
                  >
                    {updateCheck.has_update
                      ? '发现新版本'
                      : updateCheck.component_changed === false
                      ? '本版桌面端无变更'
                      : '已是最新'}
                  </span>
                )}
              </div>
              {updateCheck?.release_notes && (
                <pre className="mt-1.5 max-h-24 overflow-y-auto scroll-area whitespace-pre-wrap text-[11px] font-sans text-[var(--text-secondary)] bg-[var(--bg-surface)] p-2 rounded-lg border border-[var(--border-subtle)]">
                  {updateCheck.release_notes}
                </pre>
              )}
            </div>

            {/* Mirror & Proxy configuration (same options as Master) */}
            <div className="space-y-2.5">
              <div className="flex items-center justify-between p-3 rounded-xl bg-[var(--bg-subtle)]/50 border border-[var(--border-subtle)]">
                <div>
                  <div className="text-xs font-medium">GitHub 加速源</div>
                  <div className="text-[11px] text-[var(--text-muted)]">
                    关闭则直连 GitHub（可配合下方代理使用）
                  </div>
                </div>
                <Switch
                  checked={updateCfg.use_github_mirror}
                  onChange={() => setUpdateCfg((c) => ({ ...c, use_github_mirror: !c.use_github_mirror }))}
                />
              </div>

              <Field label="加速源地址">
                <input
                  value={updateCfg.github_mirror}
                  onChange={(e) => setUpdateCfg((c) => ({ ...c, github_mirror: e.target.value }))}
                  placeholder="https://ghfast.top/"
                  className={inputMonoCls}
                />
              </Field>

              <Field label="更新代理地址（可选，支持 http / https / socks5）">
                <input
                  value={updateCfg.proxy_url}
                  onChange={(e) => setUpdateCfg((c) => ({ ...c, proxy_url: e.target.value }))}
                  placeholder="http://127.0.0.1:7897 或 socks5://127.0.0.1:1080"
                  className={inputMonoCls}
                />
              </Field>
            </div>

            {/* Live download / verify progress */}
            {upd && (upd.active || upd.stage === 'ready' || upd.stage === 'error') && (
              <div
                className={`p-3 rounded-xl text-xs space-y-1.5 border ${
                  upd.stage === 'error'
                    ? 'bg-[var(--status-err-bg)] text-[var(--status-err)] border-[var(--status-err)]/30'
                    : upd.stage === 'ready'
                    ? 'bg-[var(--status-ok-bg)] text-[var(--status-ok)] border-[var(--status-ok)]/30'
                    : 'bg-[var(--bg-subtle)] text-[var(--text-primary)] border-[var(--border-subtle)]'
                }`}
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="truncate">{upd.message || upd.stage}</span>
                  {upd.stage === 'downloading' && upd.total_bytes > 0 && (
                    <span className="font-mono-num shrink-0 text-[11px]">{pct}%</span>
                  )}
                </div>
                {upd.stage === 'downloading' && (
                  <>
                    <div className="h-1.5 w-full rounded-full bg-black/10 dark:bg-white/10 overflow-hidden">
                      <div
                        className="h-full rounded-full bg-[var(--accent-primary)] transition-all"
                        style={{ width: `${upd.total_bytes > 0 ? pct : 30}%` }}
                      />
                    </div>
                    <div className="text-[11px] font-mono-num text-[var(--text-muted)]">
                      {formatBytes(upd.downloaded_bytes)}
                      {upd.total_bytes > 0 ? ` / ${formatBytes(upd.total_bytes)}` : ''}
                    </div>
                  </>
                )}
                {upd.error && <div className="text-[11px] break-all">{upd.error}</div>}
                {upd.stage === 'ready' && upd.installer_path && (
                  <div className="pt-1 flex justify-end">
                    <button
                      type="button"
                      onClick={handleManualLaunchInstaller}
                      disabled={launchingInstaller}
                      className="h-7 px-2.5 rounded-lg text-[11px] font-medium bg-[var(--accent-primary)] text-[var(--accent-primary-fg)] hover:bg-[var(--accent-primary-hover)] cursor-pointer disabled:opacity-50"
                    >
                      {launchingInstaller ? '正在启动安装程序...' : '立即运行安装程序并退出'}
                    </button>
                  </div>
                )}
              </div>
            )}

            {updateBanner && (
              <div
                className={`px-3 py-2 rounded-lg text-xs ${
                  updateBanner.type === 'ok'
                    ? 'bg-[var(--status-ok-bg)] text-[var(--status-ok)]'
                    : 'bg-[var(--status-err-bg)] text-[var(--status-err)]'
                }`}
              >
                {updateBanner.text}
              </div>
            )}

            {/* Footer actions */}
            <div className="flex items-center justify-between gap-2 pt-2.5 border-t border-[var(--border-subtle)]">
              <button
                type="button"
                onClick={handleSaveUpdateCfg}
                disabled={savingUpdateCfg || Boolean(upd?.active)}
                className="h-8 px-2.5 rounded-lg text-xs border border-[var(--border-subtle)] hover:bg-[var(--bg-subtle)] cursor-pointer disabled:opacity-50"
              >
                {savingUpdateCfg ? '保存中...' : '保存配置'}
              </button>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={handleCheckClientUpdate}
                  disabled={checkingUpdate || Boolean(upd?.active)}
                  className="inline-flex items-center gap-1 h-8 px-2.5 rounded-lg text-xs border border-[var(--border-subtle)] hover:bg-[var(--bg-subtle)] cursor-pointer disabled:opacity-50"
                >
                  <RefreshCw className={`w-3.5 h-3.5 ${checkingUpdate ? 'animate-spin' : ''}`} />
                  {checkingUpdate ? '检查中...' : '检查更新'}
                </button>
                <button
                  type="button"
                  onClick={handleStartClientUpdate}
                  disabled={
                    Boolean(upd?.active) ||
                    launchingInstaller ||
                    Boolean(updateCheck && !updateCheck.has_update && updateCheck.component_changed === false)
                  }
                  className="inline-flex items-center gap-1 h-8 px-3 rounded-lg text-xs font-medium bg-[var(--accent-primary)] text-[var(--accent-primary-fg)] hover:bg-[var(--accent-primary-hover)] cursor-pointer disabled:opacity-50"
                >
                  <Download className="w-3.5 h-3.5" />
                  {upd?.active
                    ? '下载中...'
                    : updateCheck?.has_update
                    ? `更新至 ${updateCheck.latest_version}`
                    : updateCheck?.component_changed === false
                    ? '桌面端无更新'
                    : '拉取最新版'}
                </button>
              </div>
            </div>
          </div>
        </div>
      </div>
    );
  };

  const renderTunnelModal = () => {
    if (!modalOpen) return null;
    const selectedNode = nodes.find((n) => n.id === Number(form.node_id));
    const isWebProto = form.protocol === 'http' || form.protocol === 'https';

    return (
      <div className="fixed inset-0 z-40 flex items-center justify-center p-4 bg-black/40 backdrop-blur-[3px] fade-in">
        <div className="w-full max-w-md rounded-2xl bg-[var(--bg-surface)] border border-[var(--border-subtle)] overflow-hidden shadow-2xl pop-in">
          <div className="flex items-center justify-between px-4 py-3.5 border-b border-[var(--border-subtle)]">
            <div className="flex items-center gap-2.5 min-w-0">
              <div className="w-7 h-7 rounded-lg bg-[var(--bg-subtle)] flex items-center justify-center text-[var(--text-secondary)]">
                {editing ? <Pencil className="w-3.5 h-3.5" /> : <Plus className="w-4 h-4" />}
              </div>
              <span className="text-[12.5px] font-semibold tracking-tight truncate">
                {editing ? `编辑隧道 · ${editing.name}` : '新建隧道'}
              </span>
            </div>
            <button onClick={() => setModalOpen(false)} className="icon-btn w-7 h-7" title="关闭">
              <X className="w-3.5 h-3.5" />
            </button>
          </div>

          <form onSubmit={handleSaveTunnel} className="p-4 space-y-3 max-h-[74vh] overflow-y-auto scroll-area">
            <div className="grid grid-cols-2 gap-3">
              <Field label="隧道名称">
                <input
                  value={form.name}
                  onChange={(e) => setForm({ ...form, name: e.target.value })}
                  placeholder="如：本地 API"
                  className={inputCls}
                  required
                />
              </Field>
              <Field label="协议">
                <select
                  value={form.protocol}
                  onChange={(e) => setForm({ ...form, protocol: e.target.value as TunnelProtocol })}
                  className={inputCls}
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
                className={inputCls}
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
                  className={inputMonoCls}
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
                  className={inputMonoCls}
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
                  className={inputMonoCls}
                />
              </Field>
            ) : (
              <Field
                label={`泛子域名前缀（HTTP+HTTPS 共用：${form.subdomain || '<prefix>'}.${selectedNode?.subdomain_host || '未配置'}）`}
              >
                <input
                  value={form.subdomain}
                  onChange={(e) => setForm({ ...form, subdomain: e.target.value.toLowerCase() })}
                  placeholder="demo-app"
                  className={inputMonoCls}
                  required
                />
              </Field>
            )}

            {(checkingTarget || checkRes) && (
              <div
                className={`px-3 py-2 rounded-lg text-xs border space-y-1 ${
                  checkingTarget
                    ? 'bg-[var(--bg-subtle)] text-[var(--text-secondary)] border-[var(--border-subtle)]'
                    : checkRes?.valid
                    ? 'bg-[var(--status-ok-bg)] text-[var(--status-ok)] border-[var(--status-ok)]/30'
                    : 'bg-[var(--status-err-bg)] text-[var(--status-err)] border-[var(--status-err)]/30'
                }`}
              >
                <div className="flex items-start gap-1.5">
                  {checkingTarget ? (
                    <RefreshCw className="w-3.5 h-3.5 shrink-0 mt-0.5 animate-spin" />
                  ) : checkRes?.valid ? (
                    <CheckCircle2 className="w-3.5 h-3.5 shrink-0 mt-0.5" />
                  ) : (
                    <AlertCircle className="w-3.5 h-3.5 shrink-0 mt-0.5" />
                  )}
                  <span>{checkingTarget ? '正在校验端口 / 域名前缀有效性...' : checkRes?.message}</span>
                </div>
                {!checkingTarget && checkRes?.warning && (
                  <div className="flex items-start gap-1.5 text-[11px] text-[var(--status-warn)] bg-[var(--status-warn-bg)] px-2 py-1.5 rounded-md mt-1">
                    <AlertTriangle className="w-3.5 h-3.5 shrink-0 mt-0.5" />
                    <span>{checkRes.warning}</span>
                  </div>
                )}
              </div>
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
                disabled={saving || checkingTarget || (checkRes !== null && !checkRes.valid)}
                className="h-8 px-3.5 rounded-lg text-xs font-medium bg-[var(--accent-primary)] text-[var(--accent-primary-fg)] hover:bg-[var(--accent-primary-hover)] cursor-pointer disabled:opacity-45"
              >
                {saving ? '保存中...' : '保存并立即生效'}
              </button>
            </div>
          </form>
        </div>
      </div>
    );
  };

  // ------------------------------------------------------------------
  // Shell
  // ------------------------------------------------------------------
  const loggedIn = Boolean(engine?.logged_in && engine?.session);
  const runtimeStatusMap = new Map((engine?.statuses || []).map((s) => [s.tunnel_id, s]));
  const runningTunnels = tunnels.filter((t) => {
    if (!t.enabled) return false;
    if (!engine || engine.paused) return false;
    const status = runtimeStatusMap.get(t.id)?.status || t.run_status;
    return status === 'running';
  }).length;
  const onlineNodes = nodes.filter((n) => n.status === 'online').length;
  const totalTraffic = tunnels.reduce((sum, t) => sum + t.traffic_in_bytes + t.traffic_out_bytes, 0);
  const accountTrafficUsed = accountUser ? accountUser.traffic_used_bytes : totalTraffic;
  const trafficQuotaBytes = accountUser?.traffic_quota_bytes ?? 0;
  const trafficQuotaPct =
    trafficQuotaBytes > 0
      ? Math.min(100, Math.round((accountTrafficUsed / trafficQuotaBytes) * 100))
      : 0;
  const trafficExhausted = trafficQuotaBytes > 0 && accountTrafficUsed >= trafficQuotaBytes;
  const maxTunnels = accountUser?.max_tunnels ?? 0;
  const tunnelQuotaPct =
    maxTunnels > 0 ? Math.min(100, Math.round((tunnels.length / maxTunnels) * 100)) : 0;
  const tunnelFull = maxTunnels > 0 && tunnels.length >= maxTunnels;
  const maxBandwidthMbps = accountUser?.max_bandwidth_mbps ?? 0;

  const connectionTone = !engine
    ? { label: '启动中', dot: 'bg-[var(--text-muted)]', chip: 'bg-[var(--status-muted-bg)] text-[var(--status-muted)]' }
    : engine.displaced
    ? { label: '已在别处连接', dot: 'bg-[var(--status-warn)]', chip: 'bg-[var(--status-warn-bg)] text-[var(--status-warn)]' }
    : engine.paused
    ? { label: '已暂停', dot: 'bg-[var(--status-warn)]', chip: 'bg-[var(--status-warn-bg)] text-[var(--status-warn)]' }
    : engine.connected
    ? { label: '服务器已连接', dot: 'bg-[var(--status-ok)]', chip: 'bg-[var(--status-ok-bg)] text-[var(--status-ok)]' }
    : { label: '连接中断 · 重试中', dot: 'bg-[var(--status-err)]', chip: 'bg-[var(--status-err-bg)] text-[var(--status-err)]' };

  const versionLabel = engine?.version
    ? engine.version.startsWith('v')
      ? engine.version
      : `v${engine.version}`
    : 'Desktop';

  const createDisabledReason = masterErr
    ? '节点列表加载失败，请先处理上方错误后重试'
    : !masterLoaded
    ? '正在加载可用节点...'
    : nodes.length === 0
    ? '当前账号暂无可用节点，请先在 Master 管理面板添加节点或分配节点权限'
    : undefined;

  return (
    <div className="h-full flex flex-col bg-[var(--bg-canvas)] text-[var(--text-primary)] overflow-hidden">
      {/* Frameless window titlebar */}
      <header className="titlebar relative z-50 shrink-0 h-10 flex items-stretch border-b border-[var(--border-subtle)]">
        <div data-tauri-drag-region className="flex items-center gap-2.5 pl-3.5 pr-3 flex-1 min-w-0">
          <div
            data-tauri-drag-region
            className="brand-mark w-[22px] h-[22px] rounded-[7px] flex items-center justify-center shrink-0"
          >
            <svg width="12" height="12" viewBox="0 0 12 12" fill="none" className="pointer-events-none">
              <path
                d="M2 9.5V2.5l4 4.5 4-4.5v7"
                stroke="white"
                strokeWidth="1.4"
                strokeLinecap="round"
                strokeLinejoin="round"
              />
            </svg>
          </div>
          <div data-tauri-drag-region className="flex items-baseline gap-2 min-w-0 pointer-events-none">
            <span className="text-[12px] font-semibold tracking-tight">MoFRP</span>
            <span className="text-[10px] text-[var(--text-muted)] font-mono-num">
              {versionLabel}
            </span>
          </div>
          {loggedIn && (
            <span
              data-tauri-drag-region
              className={`pointer-events-none ml-1 inline-flex items-center gap-1.5 px-2 py-0.5 rounded-full text-[10px] font-medium ${connectionTone.chip}`}
            >
              <span className={`w-1.5 h-1.5 rounded-full ${connectionTone.dot} ${engine?.connected && !engine?.paused ? 'status-pulse' : ''}`} />
              {connectionTone.label}
            </span>
          )}
        </div>

        <div className="flex items-center gap-0.5 pr-1.5">
          <button
            onClick={() => {
              setUpdateBanner(null);
              setUpdateModalOpen(true);
            }}
            className="icon-btn relative"
            title={updateCheck?.has_update ? `发现新版本 ${updateCheck.latest_version}，点击更新` : '检查客户端更新'}
          >
            <ArrowUpCircle className="w-4 h-4" />
            {updateCheck?.has_update && (
              <span className="absolute top-1 right-1 w-1.5 h-1.5 rounded-full bg-[var(--status-warn)] ring-2 ring-[var(--bg-surface)]" />
            )}
          </button>
          <button onClick={() => setDark((d) => !d)} className="icon-btn" title="浅 / 深色主题">
            {dark ? <Sun className="w-4 h-4" /> : <Moon className="w-4 h-4" />}
          </button>
        </div>

        <WindowControls />
      </header>

      {/* Body */}
      {bootErr ? (
        <div className="flex-1 flex items-center justify-center p-6">
          <div className="max-w-sm text-center space-y-3 pop-in">
            <div className="w-11 h-11 mx-auto rounded-full bg-[var(--status-err-bg)] text-[var(--status-err)] flex items-center justify-center">
              <AlertTriangle className="w-5 h-5" />
            </div>
            <div className="text-[13px] font-semibold">核心引擎初始化失败</div>
            <p className="text-[11px] text-[var(--text-secondary)] font-mono-num break-all">{bootErr}</p>
          </div>
        </div>
      ) : !engine ? (
        <div className="flex-1 flex items-center justify-center">
          <div className="flex flex-col items-center gap-3.5">
            <div className="brand-mark w-10 h-10 rounded-xl flex items-center justify-center animate-pulse">
              <svg width="16" height="16" viewBox="0 0 12 12" fill="none">
                <path
                  d="M2 9.5V2.5l4 4.5 4-4.5v7"
                  stroke="white"
                  strokeWidth="1.4"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                />
              </svg>
            </div>
            <span className="text-[11px] text-[var(--text-muted)] tracking-wide">正在启动内存隧道引擎…</span>
          </div>
        </div>
      ) : !loggedIn || !engine.session ? (
        // ------------------------------ Login ------------------------------
        <div className="flex-1 min-h-0 overflow-y-auto scroll-area login-bg relative">
          <div className="relative min-h-full flex flex-col items-center justify-center px-6 py-10">
            <div className="w-full max-w-[380px] rise-in">
              <div className="text-center mb-6">
                <div className="brand-mark w-12 h-12 rounded-2xl mx-auto flex items-center justify-center mb-4">
                  <svg width="20" height="20" viewBox="0 0 12 12" fill="none">
                    <path
                      d="M2 9.5V2.5l4 4.5 4-4.5v7"
                      stroke="white"
                      strokeWidth="1.3"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                    />
                  </svg>
                </div>
                <h1 className="text-[19px] font-semibold tracking-tight">MoFRP</h1>
                <p className="mt-1 text-[11.5px] text-[var(--text-secondary)]">纯内存内网穿透 · 桌面客户端</p>
              </div>

              <form
                onSubmit={handleLogin}
                className="rounded-2xl bg-[var(--bg-surface)] border border-[var(--border-subtle)] p-5 space-y-4 shadow-[0_24px_70px_-40px_rgba(0,0,0,0.35)]"
              >
                <div className="grid grid-cols-2 gap-1 p-1 rounded-xl bg-[var(--bg-subtle)] border border-[var(--border-subtle)]">
                  <button
                    type="button"
                    onClick={() => {
                      setLoginErr('');
                      setLoginMode('code');
                    }}
                    className={`h-7 rounded-lg text-[11px] font-medium transition-all cursor-pointer ${
                      loginMode === 'code'
                        ? 'bg-[var(--bg-surface)] text-[var(--text-primary)] shadow-sm border border-[var(--border-subtle)]'
                        : 'text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
                    }`}
                  >
                    一键启动码
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      setLoginErr('');
                      setLoginMode('password');
                    }}
                    className={`h-7 rounded-lg text-[11px] font-medium transition-all cursor-pointer ${
                      loginMode === 'password'
                        ? 'bg-[var(--bg-surface)] text-[var(--text-primary)] shadow-sm border border-[var(--border-subtle)]'
                        : 'text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
                    }`}
                  >
                    账号密码
                  </button>
                </div>

                {loginMode === 'code' ? (
                  <>
                    <Field label="一键启动码">
                      <textarea
                        rows={3}
                        value={launchCode}
                        onChange={(e) => setLaunchCode(e.target.value)}
                        placeholder="粘贴 Master 账户列表生成的一键启动码（mofrp1_...）"
                        className="w-full p-2.5 rounded-lg text-xs font-mono-num bg-[var(--bg-surface)] border border-[var(--border-subtle)] transition-colors placeholder:text-[var(--text-muted)] focus:outline-none focus:border-[var(--border-strong)] resize-none break-all"
                        required
                      />
                    </Field>
                    <Field label="设备名称（可选）">
                      <input
                        value={deviceName}
                        onChange={(e) => setDeviceName(e.target.value)}
                        placeholder="默认使用当前计算机名"
                        className="w-full h-9 px-3 rounded-lg text-xs bg-[var(--bg-surface)] border border-[var(--border-subtle)] transition-colors placeholder:text-[var(--text-muted)] focus:outline-none focus:border-[var(--border-strong)]"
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
                        className="w-full h-9 px-3 rounded-lg text-xs font-mono-num bg-[var(--bg-surface)] border border-[var(--border-subtle)] transition-colors placeholder:text-[var(--text-muted)] focus:outline-none focus:border-[var(--border-strong)]"
                        required
                      />
                    </Field>
                    <Field label="账号">
                      <input
                        value={username}
                        onChange={(e) => setUsername(e.target.value)}
                        placeholder="输入用户名"
                        className="w-full h-9 px-3 rounded-lg text-xs bg-[var(--bg-surface)] border border-[var(--border-subtle)] transition-colors placeholder:text-[var(--text-muted)] focus:outline-none focus:border-[var(--border-strong)]"
                        required
                      />
                    </Field>
                    <Field label="密码">
                      <input
                        type="password"
                        value={password}
                        onChange={(e) => setPassword(e.target.value)}
                        placeholder="输入密码"
                        className="w-full h-9 px-3 rounded-lg text-xs bg-[var(--bg-surface)] border border-[var(--border-subtle)] transition-colors placeholder:text-[var(--text-muted)] focus:outline-none focus:border-[var(--border-strong)]"
                        required
                      />
                    </Field>
                    <Field label="设备名称（可选）">
                      <input
                        value={deviceName}
                        onChange={(e) => setDeviceName(e.target.value)}
                        placeholder="默认使用当前计算机名"
                        className="w-full h-9 px-3 rounded-lg text-xs bg-[var(--bg-surface)] border border-[var(--border-subtle)] transition-colors placeholder:text-[var(--text-muted)] focus:outline-none focus:border-[var(--border-strong)]"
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
                  className="w-full h-10 rounded-xl text-[12px] font-medium bg-[var(--accent-primary)] text-[var(--accent-primary-fg)] hover:bg-[var(--accent-primary-hover)] active:scale-[0.995] transition-all cursor-pointer disabled:opacity-50"
                >
                  {loggingIn ? '登录并连接中...' : loginMode === 'code' ? '一键登录' : '登录'}
                </button>
              </form>

              <p className="mt-4 text-center text-[10.5px] text-[var(--text-muted)] leading-relaxed">
                启动码由 Master 控制台生成 · 隧道数据仅保存在本机内存
              </p>
            </div>
          </div>
        </div>
      ) : (
        // ------------------------------ Console ------------------------------
        <div className="flex-1 min-h-0 flex flex-col">
          <div className="flex-1 min-h-0 overflow-y-auto scroll-area">
            <div className="w-full max-w-[1080px] mx-auto px-5 pt-5 pb-5">
              {/* Hero */}
              <section className="hero-card relative overflow-hidden rounded-2xl border border-[var(--border-subtle)] p-4 rise-in">
                <div className="pointer-events-none absolute inset-0" style={{ background: 'var(--hero-glow)' }} />
                <div className="relative flex items-start justify-between gap-4">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2.5 min-w-0">
                      <span className="text-[15px] font-semibold tracking-tight truncate">
                        {engine.session.device_name}
                      </span>
                    </div>
                    <p className="mt-1 text-[11px] text-[var(--text-muted)] font-mono-num truncate">
                      {engine.session.username} · #{engine.session.client_id} · {engine.session.master_url}
                    </p>
                  </div>

                  <div className="flex items-center gap-1.5 shrink-0">
                    <button
                      onClick={() =>
                        (engine.paused ? ipc?.resume() : ipc?.pause())?.then(setEngine).catch(() => {})
                      }
                      className="inline-flex items-center gap-1.5 h-8 px-3 rounded-lg text-[11px] font-medium border border-[var(--border-subtle)] bg-[var(--bg-surface)] hover:bg-[var(--bg-subtle)] transition-colors cursor-pointer"
                    >
                      {engine.paused ? <Play className="w-3.5 h-3.5" /> : <Pause className="w-3.5 h-3.5" />}
                      {engine.paused ? '恢复' : '暂停'}
                    </button>

                    <button
                      onClick={handleToggleAutostart}
                      title={autostart ? '已开启登录自启' : '点击开启登录自启（免 UAC）'}
                      className={`relative inline-flex items-center justify-center w-[30px] h-[30px] rounded-lg border transition-colors cursor-pointer ${
                        autostart
                          ? 'border-[var(--status-ok)]/40 bg-[var(--status-ok-bg)] text-[var(--status-ok)]'
                          : 'border-[var(--border-subtle)] text-[var(--text-secondary)] hover:bg-[var(--bg-subtle)]'
                      }`}
                    >
                      <Power className="w-3.5 h-3.5" />
                      {autostart && (
                        <span className="absolute -top-0.5 -right-0.5 w-1.5 h-1.5 rounded-full bg-[var(--status-ok)] ring-2 ring-[var(--bg-surface)]" />
                      )}
                    </button>

                    <button
                      onClick={() => {
                        if (confirm('退出当前账号并断开本机全部隧道？')) {
                          ipc?.logout().then(setEngine).catch(() => {});
                        }
                      }}
                      className="icon-btn"
                      title="退出登录"
                    >
                      <LogOut className="w-4 h-4" />
                    </button>
                  </div>
                </div>

                <div className="relative mt-4 grid grid-cols-3 gap-2">
                  <Stat icon={Activity} label="运行中隧道" value={`${runningTunnels}/${tunnels.length}`} />
                  <Stat icon={Server} label="在线节点" value={`${onlineNodes}/${nodes.length}`} />
                  <Stat icon={ArrowDownUp} label="账号已用流量" value={formatBytes(accountTrafficUsed)} />
                </div>

                {accountUser && (
                  <div className="relative mt-2.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface)]/80 px-3 py-2.5 grid grid-cols-3 gap-3">
                    {/* Traffic quota */}
                    <div className="min-w-0 space-y-1">
                      <div className="flex items-center justify-between gap-1 text-[10px]">
                        <span className="inline-flex items-center gap-1 text-[var(--text-muted)]">
                          <HardDrive className="w-3 h-3 shrink-0" />
                          流量配额
                        </span>
                        {trafficQuotaBytes > 0 ? (
                          <span
                            className={`font-mono-num font-medium ${
                              trafficExhausted || trafficQuotaPct >= 90
                                ? 'text-[var(--status-err)]'
                                : trafficQuotaPct >= 75
                                ? 'text-[var(--status-warn)]'
                                : 'text-[var(--text-secondary)]'
                            }`}
                          >
                            {trafficExhausted ? '已耗尽' : `${trafficQuotaPct}%`}
                          </span>
                        ) : (
                          <span className="text-[var(--text-muted)]">不限</span>
                        )}
                      </div>
                      <div className="font-mono-num text-[11px] font-medium truncate">
                        {formatBytes(accountTrafficUsed)}
                        <span className="text-[var(--text-muted)] font-normal">
                          {' / '}
                          {trafficQuotaBytes > 0 ? formatBytes(trafficQuotaBytes) : '不限'}
                        </span>
                      </div>
                      {trafficQuotaBytes > 0 && (
                        <div className="h-1 rounded-full bg-[var(--bg-subtle)] overflow-hidden">
                          <div
                            className="h-full rounded-full transition-all duration-300"
                            style={{
                              width: `${trafficQuotaPct}%`,
                              backgroundColor:
                                trafficQuotaPct >= 90
                                  ? 'var(--status-err)'
                                  : trafficQuotaPct >= 75
                                  ? 'var(--status-warn)'
                                  : 'var(--status-ok)',
                            }}
                          />
                        </div>
                      )}
                    </div>

                    {/* Tunnel count quota */}
                    <div className="min-w-0 space-y-1 border-l border-[var(--border-subtle)] pl-3">
                      <div className="flex items-center justify-between gap-1 text-[10px]">
                        <span className="inline-flex items-center gap-1 text-[var(--text-muted)]">
                          <Layers className="w-3 h-3 shrink-0" />
                          隧道配额
                        </span>
                        {maxTunnels > 0 ? (
                          <span
                            className={`font-mono-num font-medium ${
                              tunnelFull
                                ? 'text-[var(--status-err)]'
                                : tunnelQuotaPct >= 80
                                ? 'text-[var(--status-warn)]'
                                : 'text-[var(--text-secondary)]'
                            }`}
                          >
                            {tunnelFull ? '已满' : `${tunnelQuotaPct}%`}
                          </span>
                        ) : (
                          <span className="text-[var(--text-muted)]">不限</span>
                        )}
                      </div>
                      <div className="font-mono-num text-[11px] font-medium truncate">
                        {tunnels.length}
                        <span className="text-[var(--text-muted)] font-normal">
                          {' / '}
                          {maxTunnels > 0 ? `${maxTunnels} 条` : '不限'}
                        </span>
                      </div>
                      {maxTunnels > 0 && (
                        <div className="h-1 rounded-full bg-[var(--bg-subtle)] overflow-hidden">
                          <div
                            className="h-full rounded-full transition-all duration-300"
                            style={{
                              width: `${tunnelQuotaPct}%`,
                              backgroundColor:
                                tunnelFull
                                  ? 'var(--status-err)'
                                  : tunnelQuotaPct >= 80
                                  ? 'var(--status-warn)'
                                  : 'var(--status-ok)',
                            }}
                          />
                        </div>
                      )}
                    </div>

                    {/* Bandwidth limit */}
                    <div className="min-w-0 space-y-1 border-l border-[var(--border-subtle)] pl-3">
                      <div className="flex items-center justify-between gap-1 text-[10px]">
                        <span className="inline-flex items-center gap-1 text-[var(--text-muted)]">
                          <Gauge className="w-3 h-3 shrink-0" />
                          带宽上限
                        </span>
                        {maxBandwidthMbps <= 0 && (
                          <span className="text-[var(--text-muted)]">不限</span>
                        )}
                      </div>
                      <div className="font-mono-num text-[11px] font-medium truncate">
                        {maxBandwidthMbps > 0 ? `${maxBandwidthMbps} Mbps` : '不限速'}
                      </div>
                      <div className="text-[10px] text-[var(--text-muted)] truncate">
                        {maxBandwidthMbps > 0 ? '单隧道速率上限' : '未限制单隧道速率'}
                      </div>
                    </div>
                  </div>
                )}
              </section>

              {engine.displaced && (
                <div className="mt-3 px-3.5 py-2.5 rounded-xl border border-[var(--status-warn)]/35 bg-[var(--status-warn-bg)] text-[var(--status-warn)] flex items-center justify-between gap-3">
                  <div className="flex items-start gap-2 min-w-0">
                    <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5" />
                    <div className="text-[11.5px] leading-relaxed min-w-0">
                      <span className="font-medium">该设备（#{engine.session.client_id}）已在其他实例建立连接</span>
                      <span className="opacity-90">
                        ，本机已停止自动重连以避免反复互踢。如需改由本机接管，请先关闭另一实例或点击右侧按钮。
                      </span>
                    </div>
                  </div>
                  <button
                    onClick={handleReconnect}
                    disabled={reconnecting}
                    className="shrink-0 h-7 px-2.5 rounded-lg text-[11px] font-medium bg-[var(--bg-surface)] text-[var(--text-primary)] border border-[var(--border-subtle)] hover:bg-[var(--bg-subtle)] transition-colors cursor-pointer disabled:opacity-50"
                  >
                    {reconnecting ? '连接中...' : '重新接管'}
                  </button>
                </div>
              )}

              {masterErr && (
                <div className="mt-3 px-3.5 py-2.5 rounded-xl border border-[var(--status-err)]/35 bg-[var(--status-err-bg)] text-[var(--status-err)] flex items-center justify-between gap-3">
                  <div className="flex items-start gap-2 min-w-0">
                    <AlertCircle className="w-4 h-4 shrink-0 mt-0.5" />
                    <div className="text-[11.5px] leading-relaxed min-w-0">
                      <span className="font-medium">无法拉取节点与隧道列表：</span>
                      <span className="break-all">{masterErr.message}</span>
                    </div>
                  </div>
                  <div className="flex items-center gap-1.5 shrink-0">
                    <button
                      onClick={loadMasterData}
                      className="h-7 px-2.5 rounded-lg text-[11px] font-medium bg-[var(--bg-surface)] text-[var(--text-primary)] border border-[var(--border-subtle)] hover:bg-[var(--bg-subtle)] transition-colors cursor-pointer"
                    >
                      重试
                    </button>
                    {masterErr.needRelogin && (
                      <button
                        onClick={() => ipc?.logout().then(setEngine).catch(() => {})}
                        className="h-7 px-2.5 rounded-lg text-[11px] font-medium bg-[var(--accent-primary)] text-[var(--accent-primary-fg)] hover:bg-[var(--accent-primary-hover)] transition-colors cursor-pointer"
                      >
                        重新登录
                      </button>
                    )}
                  </div>
                </div>
              )}

              {/* Toolbar */}
              <div className="mt-5 mb-2.5 flex items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <h2 className="text-[12.5px] font-semibold tracking-tight">我的隧道</h2>
                  <span className="px-1.5 py-0.5 rounded-md bg-[var(--bg-subtle)] border border-[var(--border-subtle)] text-[10px] font-mono-num text-[var(--text-secondary)]">
                    {tunnels.length}
                  </span>
                </div>
                <div className="flex items-center gap-1.5">
                  <button
                    onClick={loadMasterData}
                    title="刷新列表"
                    className="inline-flex items-center justify-center w-8 h-8 rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface)] text-[var(--text-secondary)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-subtle)] transition-colors cursor-pointer"
                  >
                    <RefreshCw className="w-3.5 h-3.5" />
                  </button>
                  <button
                    onClick={openCreate}
                    disabled={nodes.length === 0}
                    title={createDisabledReason}
                    className="inline-flex items-center gap-1.5 h-8 px-3 rounded-lg text-[11px] font-medium bg-[var(--accent-primary)] text-[var(--accent-primary-fg)] hover:bg-[var(--accent-primary-hover)] transition-colors cursor-pointer disabled:opacity-45 disabled:cursor-not-allowed"
                  >
                    <Plus className="w-3.5 h-3.5" />
                    新建隧道
                  </button>
                </div>
              </div>

              {/* Tunnels */}
              {tunnels.length === 0 ? (
                <div className="py-16 px-6 text-center rounded-2xl border border-dashed border-[var(--border-strong)] bg-[var(--bg-surface)]">
                  <div className="w-11 h-11 mx-auto rounded-xl bg-[var(--bg-subtle)] text-[var(--text-muted)] flex items-center justify-center mb-3">
                    <Cable className="w-5 h-5" />
                  </div>
                  <p className="text-[13px] font-medium">
                    {masterErr
                      ? '未能加载账号隧道'
                      : masterLoaded && nodes.length === 0
                      ? '暂无可用节点'
                      : '暂无账号隧道'}
                  </p>
                  <p className="text-[11px] text-[var(--text-muted)] mt-1 max-w-[340px] mx-auto leading-relaxed">
                    {masterErr
                      ? '请先点击上方「重试」或「重新登录」恢复与 Master 的接口通信'
                      : masterLoaded && nodes.length === 0
                      ? '当前账号下还没有可用节点，请先在 Master 管理面板添加节点或分配节点权限后再新建隧道'
                      : '点击「新建隧道」，或在 Web 控制台添加映射，改动会实时热更新到本机'}
                  </p>
                  <button
                    onClick={openCreate}
                    disabled={nodes.length === 0}
                    title={createDisabledReason}
                    className="mt-4 inline-flex items-center gap-1.5 h-8 px-3 rounded-lg text-[11px] font-medium border border-[var(--border-subtle)] bg-[var(--bg-surface)] hover:bg-[var(--bg-subtle)] transition-colors cursor-pointer disabled:opacity-45 disabled:cursor-not-allowed"
                  >
                    <Plus className="w-3.5 h-3.5" />
                    新建隧道
                  </button>
                </div>
              ) : (
                <div className="grid gap-2.5 lg:grid-cols-2">
                  {tunnels.map((t) => {
                    const rt = runtimeStatusMap.get(t.id);
                    const liveStatus = !t.enabled || engine.paused ? 'stopped' : rt?.status || t.run_status;
                    const liveErr = rt?.error || t.last_error;
                    const ep = formatTunnelEndpoint(t);

                    const statusBadge =
                      liveStatus === 'running'
                        ? {
                            cls: 'bg-[var(--status-ok-bg)] text-[var(--status-ok)]',
                            dot: 'bg-[var(--status-ok)] status-pulse',
                            label: '运行中',
                          }
                        : liveStatus === 'connecting'
                        ? {
                            cls: 'bg-[var(--status-warn-bg)] text-[var(--status-warn)]',
                            dot: 'bg-[var(--status-warn)] status-pulse',
                            label: '连接中',
                          }
                        : liveStatus === 'error'
                        ? {
                            cls: 'bg-[var(--status-err-bg)] text-[var(--status-err)]',
                            dot: 'bg-[var(--status-err)]',
                            label: '异常',
                          }
                        : {
                            cls: 'bg-[var(--status-muted-bg)] text-[var(--status-muted)]',
                            dot: 'bg-[var(--status-muted)]',
                            label: '已停止',
                          };

                    return (
                      <div
                        key={t.id}
                        className="tunnel-card group rounded-xl border border-[var(--border-subtle)] p-3.5 flex items-start gap-3 hover:border-[var(--border-strong)]"
                      >
                        <div className="min-w-0 flex-1 space-y-1.5">
                          <div className="flex items-center gap-2 flex-wrap">
                            <span className="font-mono-num uppercase text-[9.5px] font-semibold tracking-[0.06em] px-1.5 py-0.5 rounded-md bg-[var(--bg-subtle)] border border-[var(--border-subtle)] text-[var(--text-secondary)]">
                              {t.protocol}
                            </span>
                            <span className="text-[13px] font-medium truncate max-w-[190px]">{t.name}</span>
                            <span
                              className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded-full text-[9.5px] font-medium ${statusBadge.cls}`}
                            >
                              <span className={`w-1 h-1 rounded-full ${statusBadge.dot}`} />
                              {statusBadge.label}
                            </span>
                            <span className="text-[10.5px] text-[var(--text-muted)] truncate">
                              · {t.node?.name || `节点 #${t.node_id}`}
                            </span>
                          </div>

                          <div className="flex items-center gap-1.5 text-[11.5px] font-mono-num text-[var(--text-secondary)] min-w-0">
                            <span className="truncate">{t.local_ip}:{t.local_port}</span>
                            <span className="text-[var(--text-muted)] shrink-0">→</span>
                            <span className="text-[var(--text-primary)] truncate">{ep}</span>
                            <button
                              onClick={() => copyEndpoint(t)}
                              className="shrink-0 p-0.5 rounded-md text-[var(--text-muted)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-subtle)] transition-colors cursor-pointer"
                              title="复制公网入口"
                            >
                              {copiedId === t.id ? (
                                <Check className="w-3.5 h-3.5 text-[var(--status-ok)]" />
                              ) : (
                                <Copy className="w-3.5 h-3.5" />
                              )}
                            </button>
                          </div>

                          <div className="flex items-center gap-1.5 text-[10.5px] text-[var(--text-muted)] min-w-0">
                            <ArrowDownUp className="w-3 h-3 shrink-0" />
                            <span className="font-mono-num shrink-0">
                              {formatBytes(t.traffic_in_bytes + t.traffic_out_bytes)}
                            </span>
                            {liveErr && (
                              <span className="text-[var(--status-err)] truncate" title={liveErr}>
                                · {liveErr}
                              </span>
                            )}
                          </div>
                        </div>

                        <div className="shrink-0 flex items-center gap-1">
                          <Switch
                            checked={t.enabled}
                            onChange={async () => {
                              await masterApi?.toggleTunnel(t.id);
                              await loadMasterData();
                            }}
                          />
                          <button onClick={() => openEdit(t)} className="icon-btn w-7 h-7" title="编辑">
                            <Pencil className="w-3.5 h-3.5" />
                          </button>
                          <button
                            onClick={async () => {
                              if (!confirm(`确定删除隧道「${t.name}」吗？`)) return;
                              await masterApi?.deleteTunnel(t.id);
                              await loadMasterData();
                            }}
                            className="icon-btn danger w-7 h-7"
                            title="删除"
                          >
                            <Trash2 className="w-3.5 h-3.5" />
                          </button>
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </div>
          </div>

          {/* Live log drawer */}
          <div className="shrink-0 border-t border-[var(--border-subtle)] bg-[var(--bg-surface)]">
            <div className="h-9 pl-4 pr-2 flex items-center justify-between">
              <button
                onClick={() => setLogsOpen((v) => !v)}
                className="flex-1 h-full flex items-center gap-1.5 text-[11px] text-[var(--text-secondary)] hover:text-[var(--text-primary)] transition-colors cursor-pointer"
              >
                <Terminal className="w-3.5 h-3.5" />
                <span>实时运行日志</span>
                <span className="font-mono-num text-[10px] text-[var(--text-muted)]">({logs.length})</span>
              </button>
              <div className="flex items-center gap-0.5">
                {logsOpen && logs.length > 0 && (
                  <button
                    onClick={() => setLogs([])}
                    className="inline-flex items-center justify-center h-6 px-1.5 rounded-md text-[10px] text-[var(--text-muted)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-subtle)] transition-colors cursor-pointer"
                    title="清空本地日志显示"
                  >
                    清空
                  </button>
                )}
                <button
                  onClick={() => setLogsOpen((v) => !v)}
                  className="inline-flex items-center justify-center w-6 h-6 rounded-md text-[var(--text-secondary)] hover:bg-[var(--bg-subtle)] transition-colors cursor-pointer"
                  title={logsOpen ? '收起日志' : '展开日志'}
                >
                  {logsOpen ? <ChevronDown className="w-3.5 h-3.5" /> : <ChevronUp className="w-3.5 h-3.5" />}
                </button>
              </div>
            </div>

            {logsOpen && (
              <div className="h-48 overflow-y-auto scroll-area px-4 pb-3 pt-1.5 border-t border-[var(--border-subtle)] bg-[var(--bg-canvas)] font-mono-num text-[11px]">
                {logs.length === 0 ? (
                  <div className="text-[var(--text-muted)] py-3">暂无日志</div>
                ) : (
                  logs.map((l, idx) => {
                    const lvl =
                      l.level === 'error'
                        ? 'bg-[var(--status-err-bg)] text-[var(--status-err)]'
                        : l.level === 'warn'
                        ? 'bg-[var(--status-warn-bg)] text-[var(--status-warn)]'
                        : 'bg-[var(--bg-subtle)] text-[var(--text-secondary)]';
                    return (
                      <div key={idx} className="flex items-start gap-2 leading-[1.7] py-0.5">
                        <span className="text-[var(--text-muted)] shrink-0 tabular-nums">{l.time}</span>
                        <span
                          className={`shrink-0 mt-[2px] px-1 rounded text-[8.5px] font-semibold uppercase tracking-wider ${lvl}`}
                        >
                          {l.level}
                        </span>
                        <span className="text-[var(--text-primary)] break-all selectable">{l.message}</span>
                      </div>
                    );
                  })
                )}
                <div ref={logsEndRef} />
              </div>
            )}
          </div>
        </div>
      )}

      {renderUpdateModal()}
      {renderTunnelModal()}
    </div>
  );
}

// ---------------------------------------------------------------------------
// Small UI primitives
// ---------------------------------------------------------------------------

function WindowControls() {
  const inTauri = useMemo(() => isTauri(), []);
  const [maximized, setMaximized] = useState(false);

  useEffect(() => {
    if (!inTauri) return;
    const win = getCurrentWindow();
    let unlisten: (() => void) | undefined;
    const sync = () => {
      win.isMaximized().then(setMaximized).catch(() => {});
    };
    sync();
    win.onResized(sync)
      .then((fn) => {
        unlisten = fn;
      })
      .catch(() => {});
    return () => unlisten?.();
  }, [inTauri]);

  if (!inTauri) return null;
  const win = getCurrentWindow();

  return (
    <div className="flex items-stretch shrink-0">
      <button
        type="button"
        className="win-btn"
        title="最小化"
        onClick={() => {
          win.minimize().catch(() => {});
        }}
      >
        <Minus className="w-4 h-4" />
      </button>
      <button
        type="button"
        className="win-btn"
        title={maximized ? '还原' : '最大化'}
        onClick={() => {
          win.toggleMaximize().catch(() => {});
        }}
      >
        {maximized ? <Copy className="w-3.5 h-3.5" /> : <Square className="w-3.5 h-3.5" />}
      </button>
      <button
        type="button"
        className="win-btn close"
        title="关闭到托盘（隧道继续运行）"
        onClick={() => {
          win.close().catch(() => {});
        }}
      >
        <X className="w-4 h-4" />
      </button>
    </div>
  );
}

function Switch({
  checked,
  onChange,
  disabled,
}: {
  checked: boolean;
  onChange: () => void | Promise<void>;
  disabled?: boolean;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      disabled={disabled}
      onClick={onChange}
      className={`relative inline-flex h-[18px] w-8 shrink-0 items-center rounded-full transition-colors cursor-pointer disabled:opacity-50 ${
        checked ? 'bg-[var(--status-ok)]' : 'bg-[var(--border-strong)]'
      }`}
    >
      <span
        className={`inline-block h-3 w-3 transform rounded-full bg-white shadow-sm transition-transform ${
          checked ? 'translate-x-[17px]' : 'translate-x-[3px]'
        }`}
      />
    </button>
  );
}

function Stat({
  icon: Icon,
  label,
  value,
}: {
  icon: React.ComponentType<{ className?: string }>;
  label: string;
  value: string;
}) {
  return (
    <div className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface)]/70 px-3 py-2.5 flex items-center gap-2.5 min-w-0">
      <div className="w-7 h-7 rounded-lg bg-[var(--bg-subtle)] text-[var(--text-secondary)] flex items-center justify-center shrink-0">
        <Icon className="w-3.5 h-3.5" />
      </div>
      <div className="min-w-0">
        <div className="text-[14px] font-semibold font-mono-num leading-tight truncate">{value}</div>
        <div className="text-[9.5px] uppercase tracking-[0.08em] text-[var(--text-muted)] truncate">{label}</div>
      </div>
    </div>
  );
}

function Field({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <label className="block space-y-1">
      <span className="block text-[10.5px] font-medium text-[var(--text-secondary)]">{label}</span>
      {children}
    </label>
  );
}
