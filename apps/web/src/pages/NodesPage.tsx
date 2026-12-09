import React, { useCallback, useEffect, useRef, useState } from 'react';
import {
  Plus,
  Pencil,
  Trash2,
  KeyRound,
  Terminal,
  RefreshCw,
  ArrowUpCircle,
  ShieldCheck,
  AlertTriangle,
  Activity,
  ScrollText,
} from 'lucide-react';
import {
  formatBytes,
  formatTime,
  type Node,
  type NodeLogEntry,
  type SyncedComponents,
} from '@mofrp/shared';
import { useAuth } from '../context/AuthContext';
import {
  Button,
  Card,
  CopyButton,
  EmptyState,
  Input,
  Modal,
  StatusBadge,
  Switch,
} from '../components/ui';

export function NodesPage() {
  const { api, user, wsTick } = useAuth();
  const isAdmin = user?.role === 'admin';
  const [nodes, setNodes] = useState<Node[]>([]);
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<Node | null>(null);
  const [deployInfo, setDeployInfo] = useState<{ node: Node; secret: string } | null>(null);
  const [err, setErr] = useState('');
  const [saving, setSaving] = useState(false);
  const [syncedVersion, setSyncedVersion] = useState('');
  const [syncedComponents, setSyncedComponents] = useState<SyncedComponents | null>(null);
  const [masterVersion, setMasterVersion] = useState('');
  const [updatingNodeId, setUpdatingNodeId] = useState<number | null>(null);

  // Admin Node Log Viewer modal state
  const [logModalNode, setLogModalNode] = useState<Node | null>(null);
  const [nodeLogs, setNodeLogs] = useState<NodeLogEntry[]>([]);
  const [loadingLogs, setLoadingLogs] = useState(false);
  const [logErr, setLogErr] = useState('');
  const [autoRefreshLogs, setAutoRefreshLogs] = useState(true);
  const logsBottomRef = useRef<HTMLDivElement | null>(null);

  const [form, setForm] = useState({
    name: '',
    host: '',
    bind_port: 7000,
    vhost_http_port: 80,
    vhost_https_port: 443,
    subdomain_host: '',
    auto_https: false,
    allow_ports: '10000-20000',
    allow_protocols: 'tcp,udp,http,https',
    is_public: true,
    description: '',
  });

  const load = useCallback(async () => {
    try {
      const res = await api.listNodes();
      setNodes(res.nodes || []);
      if (isAdmin) {
        const ver = await api.getSystemVersion().catch(() => null);
        if (ver) {
          setMasterVersion(ver.version || '');
          setSyncedVersion(ver.synced_version || '');
          setSyncedComponents(ver.synced_components || null);
        }
      }
    } catch {
      // ignore
    }
  }, [api, isAdmin]);

  useEffect(() => {
    load();
  }, [load, wsTick]);

  const hasActiveOTA = nodes.some((n) =>
    n.update_status === 'queued' ||
    n.update_status === 'downloading' ||
    n.update_status === 'verifying' ||
    n.update_status === 'restarting'
  );

  useEffect(() => {
    if (!hasActiveOTA) return;
    const timer = window.setInterval(() => {
      load();
    }, 2500);
    return () => window.clearInterval(timer);
  }, [hasActiveOTA, load]);

  const fetchNodeLogs = useCallback(
    async (nodeId: number, silent = false) => {
      if (!silent) setLoadingLogs(true);
      setLogErr('');
      try {
        const res = await api.getNodeLogs(nodeId, 250);
        setNodeLogs(res.logs || []);
      } catch (e: any) {
        setLogErr(e?.message || '获取节点日志失败');
      } finally {
        if (!silent) setLoadingLogs(false);
      }
    },
    [api]
  );

  useEffect(() => {
    if (!logModalNode) return;
    fetchNodeLogs(logModalNode.id, false);
    if (!autoRefreshLogs) return;
    const timer = window.setInterval(() => {
      fetchNodeLogs(logModalNode.id, true);
    }, 3000);
    return () => window.clearInterval(timer);
  }, [logModalNode, autoRefreshLogs, fetchNodeLogs]);

  useEffect(() => {
    if (logModalNode && nodeLogs.length > 0) {
      logsBottomRef.current?.scrollIntoView({ behavior: 'smooth' });
    }
  }, [logModalNode, nodeLogs.length]);

  // Periodic health telemetry refresh for admins
  useEffect(() => {
    if (!isAdmin) return;
    const timer = window.setInterval(() => {
      load();
    }, 10000);
    return () => window.clearInterval(timer);
  }, [isAdmin, load]);

  const openCreate = () => {
    setEditing(null);
    setErr('');
    setForm({
      name: '',
      host: '',
      bind_port: 7000,
      vhost_http_port: 80,
      vhost_https_port: 443,
      subdomain_host: '',
      auto_https: false,
      allow_ports: '10000-20000',
      allow_protocols: 'tcp,udp,http,https',
      is_public: true,
      description: '',
    });
    setModalOpen(true);
  };

  const openEdit = (n: Node) => {
    setEditing(n);
    setErr('');
    setForm({
      name: n.name,
      host: n.host,
      bind_port: n.bind_port,
      vhost_http_port: n.vhost_http_port,
      vhost_https_port: n.vhost_https_port,
      subdomain_host: n.subdomain_host,
      auto_https: !!n.auto_https,
      allow_ports: n.allow_ports,
      allow_protocols: n.allow_protocols,
      is_public: n.is_public,
      description: n.description,
    });
    setModalOpen(true);
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setErr('');
    setSaving(true);
    try {
      if (editing) {
        await api.updateNode(editing.id, form);
        setModalOpen(false);
      } else {
        const res = await api.createNode(form);
        setModalOpen(false);
        setDeployInfo({ node: res.node, secret: res.secret });
      }
      await load();
    } catch (e: any) {
      setErr(e?.message || '保存失败');
    } finally {
      setSaving(false);
    }
  };

  const handleResetSecret = async (n: Node) => {
    if (!confirm(`重置节点「${n.name}」的密钥将导致旧密钥失效，确认继续？`)) return;
    const res = await api.resetNodeSecret(n.id);
    setDeployInfo({ node: n, secret: res.secret });
  };

  const handleDelete = async (n: Node) => {
    if (!confirm(`确定删除节点「${n.name}」吗？`)) return;
    try {
      await api.deleteNode(n.id);
      await load();
    } catch (e: any) {
      alert(e?.message || '删除失败');
    }
  };

  const handleNodeOTA = async (n: Node) => {
    const target = syncedVersion || masterVersion || '最新版本';
    if (!confirm(`确定向节点「${n.name}」下发一键更新至 ${target} 吗？\n节点将优先从 Master 内置下载仓拉取并自动重启（约中断 3 秒）。`)) {
      return;
    }
    setUpdatingNodeId(n.id);
    try {
      await api.triggerNodeUpdate(n.id);
      await load();
    } catch (e: any) {
      alert(e?.message || '触发节点更新失败');
    } finally {
      setUpdatingNodeId(null);
    }
  };

  const masterOrigin = window.location.origin;
  const oneClickInstallCmd = deployInfo
    ? `curl -fsSL ${masterOrigin}/install-node.sh | sudo bash -s -- --master ${masterOrigin} --node-id ${deployInfo.node.id} --secret ${deployInfo.secret}`
    : '';
  const deployCmd = deployInfo
    ? `./mofrp-node --master ${masterOrigin} --node-id ${deployInfo.node.id} --secret ${deployInfo.secret}`
    : '';

  return (
    <div className="space-y-5">
      <div className="flex items-center justify-between gap-3">
        <div>
          <h2 className="text-lg font-semibold tracking-tight">FRP 节点</h2>
          <p className="text-xs text-[var(--text-secondary)] mt-0.5">
            {isAdmin
              ? '纯中心化下发配置，修改端口段或泛域名后节点自动在内存中热重载'
              : '查看当前账号可用的转发节点、支持协议与开放端口范围'}
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Button variant="secondary" onClick={load}>
            <RefreshCw className="w-3.5 h-3.5" />
            刷新
          </Button>
          {isAdmin && (
            <Button onClick={openCreate}>
              <Plus className="w-3.5 h-3.5" />
              新增节点
            </Button>
          )}
        </div>
      </div>

      {nodes.length === 0 ? (
        <Card>
          <EmptyState title="暂无节点" desc={isAdmin ? '点击右上角「新增节点」生成节点部署命令' : '请联系管理员分配可用节点'} />
        </Card>
      ) : (
        <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
          {nodes.map((n) => (
            <Card key={n.id} className="p-5 space-y-4">
              <div className="flex items-start justify-between gap-3">
                <div>
                  <div className="flex items-center gap-2 flex-wrap">
                    <h3 className="text-sm font-semibold text-[var(--text-primary)]">{n.name}</h3>
                    {isAdmin && (
                      <span className="font-mono-num text-[11px] text-[var(--text-muted)]">#{n.id}</span>
                    )}
                    <StatusBadge
                      status={
                        n.status !== 'online'
                          ? 'muted'
                          : n.frps_status === 'error'
                          ? 'err'
                          : 'ok'
                      }
                      label={
                        n.status !== 'online'
                          ? '离线'
                          : n.frps_status === 'error'
                          ? '服务异常'
                          : '在线'
                      }
                    />
                    {isAdmin && n.version && (
                      <span className="px-1.5 py-0.5 rounded text-[10px] font-mono-num bg-[var(--bg-subtle)] text-[var(--text-secondary)]">
                        {n.version}
                      </span>
                    )}
                    {n.auto_https && (
                      <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[10px] font-medium bg-[var(--status-ok-bg)] text-[var(--status-ok)]">
                        <ShieldCheck className="w-3 h-3" />
                        Auto-HTTPS
                      </span>
                    )}
                    {isAdmin && !n.is_public && <StatusBadge status="warn" label="授权可见" />}
                  </div>
                  {isAdmin && n.description && (
                    <p className="text-xs text-[var(--text-secondary)] mt-1">{n.description}</p>
                  )}
                  {isAdmin && n.update_status && (
                    <div className="mt-1.5 text-[11px] font-mono-num text-[var(--status-warn)]">
                      OTA [{n.update_status}]: {n.update_message}
                    </div>
                  )}
                  {n.status === 'online' && n.frps_status === 'error' && (
                    <div className="mt-2 px-2.5 py-2 rounded-lg text-xs bg-[var(--status-err-bg)] text-[var(--status-err)] flex items-start gap-1.5">
                      <AlertTriangle className="w-3.5 h-3.5 shrink-0 mt-0.5" />
                      <span className="break-all font-mono-num text-[11px]">
                        {isAdmin && n.frps_error
                          ? `FRP 服务启动异常：${n.frps_error}`
                          : '节点 FRP 服务当前异常，请联系管理员检查节点配置与端口占用'}
                      </span>
                    </div>
                  )}
                </div>

                {isAdmin && (
                  <div className="flex items-center gap-1 shrink-0">
                    {n.status === 'online' && (() => {
                      const otaInProgress =
                        n.update_status === 'queued' ||
                        n.update_status === 'downloading' ||
                        n.update_status === 'verifying' ||
                        n.update_status === 'restarting';
                      // A synced release that did not touch node code is not an
                      // update prompt, even though the version string differs.
                      const nodeChanged = syncedComponents?.node ?? true;
                      const hasNodeUpdate =
                        Boolean(syncedVersion) && n.version !== syncedVersion && nodeChanged;
                      return (
                        <Button
                          variant={hasNodeUpdate ? 'primary' : 'secondary'}
                          size="sm"
                          disabled={updatingNodeId === n.id || otaInProgress}
                          onClick={() => handleNodeOTA(n)}
                          title={
                            nodeChanged
                              ? '从 Master 内置下载仓一键更新此节点'
                              : '本版节点端无变更；仍可手动重新部署'
                          }
                        >
                          <ArrowUpCircle className="w-3.5 h-3.5" />
                          {updatingNodeId === n.id ? '下发中...' : otaInProgress ? '更新中...' : '一键更新'}
                        </Button>
                      );
                    })()}
                    {n.status === 'online' && (
                      <Button
                        variant="ghost"
                        size="icon"
                        onClick={() => {
                          setNodeLogs([]);
                          setLogErr('');
                          setAutoRefreshLogs(true);
                          setLogModalNode(n);
                        }}
                        title="查看节点实时日志"
                      >
                        <ScrollText className="w-3.5 h-3.5" />
                      </Button>
                    )}
                    <Button variant="ghost" size="icon" onClick={() => handleResetSecret(n)} title="重置密钥并查看一键部署命令">
                      <KeyRound className="w-3.5 h-3.5" />
                    </Button>
                    <Button variant="ghost" size="icon" onClick={() => openEdit(n)} title="编辑节点">
                      <Pencil className="w-3.5 h-3.5" />
                    </Button>
                    <Button variant="ghost" size="icon" onClick={() => handleDelete(n)} title="删除节点">
                      <Trash2 className="w-3.5 h-3.5 text-[var(--status-err)]" />
                    </Button>
                  </div>
                )}
              </div>

              <div className="grid grid-cols-2 gap-x-4 gap-y-2 text-xs pt-2 border-t border-[var(--border-subtle)]">
                {isAdmin ? (
                  <div>
                    <span className="text-[var(--text-muted)]">公网地址</span>
                    <div className="font-mono-num text-[var(--text-primary)] mt-0.5">
                      {n.host}:{n.bind_port}
                    </div>
                  </div>
                ) : (
                  <div>
                    <span className="text-[var(--text-muted)]">支持协议</span>
                    <div className="font-mono-num uppercase text-[var(--text-primary)] mt-0.5">
                      {(n.allow_protocols || 'tcp,udp,http,https').split(',').map((p) => p.trim()).filter(Boolean).join(' / ')}
                    </div>
                  </div>
                )}
                <div>
                  <span className="text-[var(--text-muted)]">开放端口段</span>
                  <div className="font-mono-num text-[var(--text-primary)] mt-0.5">{n.allow_ports}</div>
                </div>
                <div>
                  <span className="text-[var(--text-muted)]">泛解析域名</span>
                  <div className="font-mono-num text-[var(--text-primary)] mt-0.5">
                    {n.subdomain_host ? `*.${n.subdomain_host}` : '未启用'}
                  </div>
                </div>
                <div>
                  <span className="text-[var(--text-muted)]">HTTP / HTTPS 端口</span>
                  <div className="font-mono-num text-[var(--text-primary)] mt-0.5">
                    {n.vhost_http_port || '—'} / {n.vhost_https_port || '—'}
                  </div>
                </div>
              </div>

              {isAdmin && n.status === 'online' && (
                <div className="p-3 rounded-lg bg-[var(--bg-subtle)]/70 border border-[var(--border-subtle)] space-y-2.5">
                  <div className="flex items-center justify-between text-[11px]">
                    <span className="inline-flex items-center gap-1.5 font-medium text-[var(--text-secondary)]">
                      <Activity className="w-3.5 h-3.5" />
                      服务器健康状态
                    </span>
                    <span className="font-mono-num text-[var(--text-muted)]">
                      {n.uptime_seconds ? `运行 ${formatUptime(n.uptime_seconds)}` : '等待心跳采样'}
                    </span>
                  </div>

                  <div className="grid grid-cols-3 gap-3">
                    <HealthBar
                      label="CPU"
                      percent={n.cpu_percent || 0}
                      detail={n.cpu_cores ? `${(n.cpu_percent || 0).toFixed(1)}% · ${n.cpu_cores}C` : `${(n.cpu_percent || 0).toFixed(1)}%`}
                    />
                    <HealthBar
                      label="内存"
                      percent={n.mem_percent || 0}
                      detail={
                        n.mem_total_bytes
                          ? `${formatBytes(n.mem_used_bytes || 0)} / ${formatBytes(n.mem_total_bytes)}`
                          : '—'
                      }
                    />
                    <HealthBar
                      label="磁盘 /"
                      percent={n.disk_percent || 0}
                      detail={
                        n.disk_total_bytes
                          ? `${formatBytes(n.disk_used_bytes || 0)} / ${formatBytes(n.disk_total_bytes)}`
                          : '—'
                      }
                    />
                  </div>

                  <div className="flex items-center justify-between gap-2 text-[11px] font-mono-num text-[var(--text-muted)] pt-1 border-t border-[var(--border-subtle)]/70 flex-wrap">
                    <span>
                      Load {(n.load_1 || 0).toFixed(2)} / {(n.load_5 || 0).toFixed(2)} / {(n.load_15 || 0).toFixed(2)}
                    </span>
                    <span>
                      ↓ {formatBytes(n.net_rx_bps || 0)}/s · ↑ {formatBytes(n.net_tx_bps || 0)}/s
                    </span>
                  </div>
                </div>
              )}

              {isAdmin && (
                <div className="flex items-center justify-between text-[11px] text-[var(--text-muted)] pt-2 border-t border-[var(--border-subtle)] font-mono-num">
                  <span>
                    {n.active_proxies} 代理 · {n.active_conns} 连接
                  </span>
                  <span>
                    {n.os_arch || '未上报'} · {formatTime(n.last_seen_at)}
                  </span>
                </div>
              )}
            </Card>
          ))}
        </div>
      )}

      {/* Create / Edit Modal */}
      <Modal
        open={modalOpen}
        title={editing ? `编辑节点 · ${editing.name}` : '新增 FRP 节点'}
        onClose={() => setModalOpen(false)}
      >
        <form onSubmit={handleSave} className="space-y-4">
          <div className="grid grid-cols-2 gap-3">
            <Input
              label="节点名称"
              value={form.name}
              onChange={(e) => setForm({ ...form, name: e.target.value })}
              placeholder="如：HK-Edge-01"
              required
            />
            <Input
              label="公网 IP 或域名"
              value={form.host}
              onChange={(e) => setForm({ ...form, host: e.target.value })}
              placeholder="1.2.3.4 或 node1.example.com"
              className="font-mono-num"
              required
            />
          </div>

          <div className="grid grid-cols-3 gap-3">
            <Input
              label="FRP 绑定端口"
              type="number"
              value={form.bind_port}
              onChange={(e) => setForm({ ...form, bind_port: Number(e.target.value) })}
              className="font-mono-num"
              required
            />
            <Input
              label="HTTP Vhost 端口"
              type="number"
              value={form.vhost_http_port}
              onChange={(e) => setForm({ ...form, vhost_http_port: Number(e.target.value) })}
              className="font-mono-num"
            />
            <Input
              label="HTTPS Vhost 端口"
              type="number"
              value={form.vhost_https_port}
              onChange={(e) => setForm({ ...form, vhost_https_port: Number(e.target.value) })}
              className="font-mono-num"
            />
          </div>

          <div className="grid grid-cols-2 gap-3">
            <Input
              label="开放端口段"
              value={form.allow_ports}
              onChange={(e) => setForm({ ...form, allow_ports: e.target.value })}
              placeholder="10000-20000,30000"
              className="font-mono-num"
              required
            />
            <Input
              label="泛解析根域名"
              value={form.subdomain_host}
              onChange={(e) => setForm({ ...form, subdomain_host: e.target.value })}
              placeholder="node1.yourdomain.com"
              className="font-mono-num"
              hint="需将 *.该域名 A/CNAME 解析至节点"
            />
          </div>

          <Input
            label="允许协议（逗号分隔）"
            value={form.allow_protocols}
            onChange={(e) => setForm({ ...form, allow_protocols: e.target.value })}
            placeholder="tcp,udp,http,https"
            className="font-mono-num"
          />

          <Input
            label="备注说明"
            value={form.description}
            onChange={(e) => setForm({ ...form, description: e.target.value })}
            placeholder="可选，如线路与带宽描述"
          />

          <div className="flex items-center justify-between py-1">
            <div>
              <div className="text-xs font-medium text-[var(--text-primary)]">全员可见</div>
              <div className="text-[11px] text-[var(--text-muted)]">关闭后仅管理员和指定授权用户可使用</div>
            </div>
            <Switch checked={form.is_public} onChange={(v) => setForm({ ...form, is_public: v })} />
          </div>

          {err && (
            <div className="px-3 py-2 rounded-lg text-xs bg-[var(--status-err-bg)] text-[var(--status-err)]">
              {err}
            </div>
          )}

          <div className="flex justify-end gap-2 pt-2">
            <Button type="button" variant="secondary" onClick={() => setModalOpen(false)}>
              取消
            </Button>
            <Button type="submit" disabled={saving}>
              {saving ? '保存中...' : editing ? '保存并下发重载' : '创建并生成启动命令'}
            </Button>
          </div>
        </form>
      </Modal>

      {/* Node Deploy Secret Modal */}
      <Modal
        open={!!deployInfo}
        title="节点一键部署命令（密钥仅展示一次）"
        onClose={() => setDeployInfo(null)}
        width="max-w-xl"
      >
        {deployInfo && (
          <div className="space-y-4">
            <p className="text-xs text-[var(--text-secondary)] leading-relaxed">
              在目标 Linux 服务器运行下方命令，将自动识别架构、优先从本 Master 下载二进制、配置 <span className="font-mono-num">systemd</span> 守护进程并启动纯内存 <span className="font-mono-num">frp/server</span>。
            </p>
            <div className="p-3.5 rounded-lg bg-[var(--bg-subtle)] border border-[var(--border-subtle)] space-y-2">
              <div className="flex items-center justify-between">
                <span className="inline-flex items-center gap-1.5 text-[11px] font-medium text-[var(--text-primary)]">
                  <Terminal className="w-3.5 h-3.5" />
                  Linux 一键安装命令（推荐 · systemd）
                </span>
                <CopyButton text={oneClickInstallCmd} label="复制一键命令" />
              </div>
              <pre className="font-mono-num text-xs text-[var(--text-primary)] whitespace-pre-wrap break-all m-0">
                {oneClickInstallCmd}
              </pre>
            </div>

            <details className="rounded-lg border border-[var(--border-subtle)] p-3 text-xs">
              <summary className="cursor-pointer text-[var(--text-secondary)] select-none">
                已有二进制？展开查看手动启动命令
              </summary>
              <div className="mt-2.5 space-y-2">
                <div className="flex justify-end">
                  <CopyButton text={deployCmd} label="复制裸命令" />
                </div>
                <pre className="font-mono-num text-[11px] text-[var(--text-secondary)] whitespace-pre-wrap break-all m-0">
                  {deployCmd}
                </pre>
              </div>
            </details>

            <div className="flex justify-end">
              <Button onClick={() => setDeployInfo(null)}>我已保存</Button>
            </div>
          </div>
        )}
      </Modal>

      {/* Admin Node Live Log Viewer Modal */}
      <Modal
        open={!!logModalNode}
        title={logModalNode ? `节点运行日志 · ${logModalNode.name} (#${logModalNode.id})` : '节点运行日志'}
        onClose={() => setLogModalNode(null)}
        width="max-w-3xl"
      >
        {logModalNode && (
          <div className="space-y-3">
            <div className="flex items-center justify-between gap-2 flex-wrap">
              <div className="flex items-center gap-3 text-xs text-[var(--text-secondary)]">
                <span>共 {nodeLogs.length} 条</span>
                <label className="inline-flex items-center gap-1.5 cursor-pointer select-none">
                  <input
                    type="checkbox"
                    checked={autoRefreshLogs}
                    onChange={(e) => setAutoRefreshLogs(e.target.checked)}
                    className="rounded cursor-pointer"
                  />
                  <span>自动刷新 (3s)</span>
                </label>
              </div>
              <div className="flex items-center gap-2">
                <CopyButton
                  text={nodeLogs.map((l) => `${l.time} [${l.level.toUpperCase()}] ${l.message}`).join('\n')}
                  label="复制日志"
                />
                <Button
                  variant="secondary"
                  size="sm"
                  onClick={() => fetchNodeLogs(logModalNode.id, false)}
                  disabled={loadingLogs}
                >
                  <RefreshCw className={`w-3.5 h-3.5 ${loadingLogs ? 'animate-spin' : ''}`} />
                  刷新
                </Button>
              </div>
            </div>

            {logErr && (
              <div className="px-3 py-2 rounded-lg text-xs bg-[var(--status-err-bg)] text-[var(--status-err)]">
                {logErr}
              </div>
            )}

            <div className="h-[420px] overflow-y-auto rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-3 font-mono-num text-[11px] space-y-1">
              {loadingLogs && nodeLogs.length === 0 ? (
                <div className="text-[var(--text-muted)]">正在拉取节点日志...</div>
              ) : nodeLogs.length === 0 ? (
                <div className="text-[var(--text-muted)]">暂无日志输出（旧版节点需先一键更新至最新版才支持在线查看日志）</div>
              ) : (
                nodeLogs.map((l, idx) => (
                  <div key={`${l.ts}-${idx}`} className="flex gap-2 leading-relaxed">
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
                    <span className="text-[var(--text-primary)] break-all whitespace-pre-wrap">{l.message}</span>
                  </div>
                ))
              )}
              <div ref={logsBottomRef} />
            </div>
          </div>
        )}
      </Modal>
    </div>
  );
}

function HealthBar({ label, percent, detail }: { label: string; percent: number; detail: string }) {
  const clamped = Math.max(0, Math.min(100, percent));
  const barColor =
    clamped >= 85
      ? 'bg-[var(--status-err)]'
      : clamped >= 70
      ? 'bg-[var(--status-warn)]'
      : 'bg-[var(--status-ok)]';

  return (
    <div className="space-y-1 min-w-0">
      <div className="flex items-center justify-between text-[11px]">
        <span className="text-[var(--text-secondary)]">{label}</span>
        <span className="font-mono-num text-[var(--text-primary)]">{clamped.toFixed(0)}%</span>
      </div>
      <div className="h-1.5 w-full rounded-full bg-black/10 dark:bg-white/10 overflow-hidden">
        <div className={`h-full rounded-full transition-all ${barColor}`} style={{ width: `${clamped}%` }} />
      </div>
      <div className="text-[10px] font-mono-num text-[var(--text-muted)] truncate" title={detail}>
        {detail}
      </div>
    </div>
  );
}

function formatUptime(sec: number): string {
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  if (d > 0) return `${d}天 ${h}时`;
  if (h > 0) return `${h}时 ${m}分`;
  return `${Math.max(1, m)}分`;
}
