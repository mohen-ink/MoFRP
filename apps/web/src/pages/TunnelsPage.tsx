import React, { useCallback, useEffect, useState } from 'react';
import { Plus, Pencil, Trash2, RefreshCw, CheckCircle2, AlertCircle, AlertTriangle } from 'lucide-react';
import {
  formatBytes,
  formatTunnelEndpoint,
  type Node,
  type Tunnel,
  type TunnelCheckResult,
  type TunnelPayload,
  type TunnelProtocol,
  type User,
} from '@mofrp/shared';
import { useAuth } from '../context/AuthContext';
import {
  Button,
  Card,
  CopyButton,
  EmptyState,
  Input,
  Modal,
  ProtoBadge,
  Select,
  StatusBadge,
  Switch,
} from '../components/ui';

interface TunnelsPageProps {
  selectedUserId?: number | null;
  users?: User[];
  onSelectUser?: (userId: number | null) => void;
  onTunnelsChanged?: () => void;
}

export function TunnelsPage({
  selectedUserId = null,
  users = [],
  onSelectUser,
  onTunnelsChanged,
}: TunnelsPageProps) {
  const { api, user, wsTick } = useAuth();
  const isAdmin = user?.role === 'admin';
  const [tunnels, setTunnels] = useState<Tunnel[]>([]);
  const [nodes, setNodes] = useState<Node[]>([]);
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<Tunnel | null>(null);
  const [err, setErr] = useState('');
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

  const load = useCallback(async () => {
    try {
      const [tRes, nRes] = await Promise.all([
        api.listTunnels(isAdmin && selectedUserId ? { user_id: selectedUserId } : undefined),
        api.listNodes(),
      ]);
      setTunnels(tRes.tunnels || []);
      setNodes(nRes.nodes || []);
    } catch {
      // ignore transient errors
    }
  }, [api, isAdmin, selectedUserId]);

  useEffect(() => {
    load();
  }, [load, wsTick]);

  const openCreate = () => {
    setEditing(null);
    setErr('');
    setCheckRes(null);
    setForm({
      user_id: isAdmin && selectedUserId ? selectedUserId : user?.id,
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
    setErr('');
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

  // Debounced live validation whenever node, protocol, remote_port, or subdomain changes
  useEffect(() => {
    if (!modalOpen || !form.node_id) {
      setCheckRes(null);
      return;
    }
    let cancelled = false;
    setCheckingTarget(true);
    const timer = window.setTimeout(async () => {
      try {
        const res = await api.checkTunnelTarget({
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
  }, [modalOpen, api, form.node_id, form.protocol, form.remote_port, form.subdomain, editing?.id]);

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (checkRes && !checkRes.valid) {
      setErr(checkRes.message);
      return;
    }
    setErr('');
    setSaving(true);
    try {
      if (editing) {
        await api.updateTunnel(editing.id, form);
      } else {
        await api.createTunnel(form);
      }
      setModalOpen(false);
      await load();
      onTunnelsChanged?.();
    } catch (e: any) {
      setErr(e?.message || '保存失败');
    } finally {
      setSaving(false);
    }
  };

  const handleToggle = async (t: Tunnel) => {
    try {
      await api.toggleTunnel(t.id);
      await load();
      onTunnelsChanged?.();
    } catch (e: any) {
      alert(e?.message || '切换失败');
    }
  };

  const handleDelete = async (t: Tunnel) => {
    if (!confirm(`确定删除隧道「${t.name}」吗？`)) return;
    await api.deleteTunnel(t.id);
    await load();
    onTunnelsChanged?.();
  };

  const selectedNode = nodes.find((n) => n.id === Number(form.node_id));
  const isWebProto = form.protocol === 'http' || form.protocol === 'https';
  const selectedUser = isAdmin && selectedUserId ? users.find((u) => u.id === selectedUserId) : null;

  return (
    <div className="space-y-5">
      <div className="flex items-center justify-between gap-3">
        <div>
          <div className="flex items-center gap-2">
            <h2 className="text-lg font-semibold tracking-tight">
              {selectedUser ? `隧道管理 · ${selectedUser.username}` : '隧道管理'}
            </h2>
            {isAdmin && selectedUserId && onSelectUser && (
              <button
                type="button"
                onClick={() => onSelectUser(null)}
                className="px-2 py-0.5 rounded-md text-[11px] bg-[var(--bg-subtle)] text-[var(--text-secondary)] hover:text-[var(--text-primary)] border border-[var(--border-subtle)] cursor-pointer"
              >
                查看全部用户
              </button>
            )}
          </div>
          <p className="text-xs text-[var(--text-secondary)] mt-0.5">
            {selectedUser
              ? `当前仅展示成员 ${selectedUser.username} 的隧道配置，变更实时推送至其在线客户端`
              : isAdmin
              ? '展示全部成员的隧道配置，可在左侧边栏按用户分组快速切换查看'
              : '隧道归属当前账号，变更实时推送至该账号下所有在线客户端内存热更新'}
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Button variant="secondary" onClick={load}>
            <RefreshCw className="w-3.5 h-3.5" />
            刷新
          </Button>
          <Button onClick={openCreate} disabled={nodes.length === 0}>
            <Plus className="w-3.5 h-3.5" />
            新建隧道
          </Button>
        </div>
      </div>

      {nodes.length === 0 && (
        <div className="px-4 py-3 rounded-xl text-xs bg-[var(--bg-subtle)] text-[var(--text-secondary)] border border-[var(--border-subtle)]">
          创建隧道前请先确保已有可用节点。
        </div>
      )}

      <Card className="overflow-hidden">
        {tunnels.length === 0 ? (
          <EmptyState title="暂无隧道" desc="点击右上角「新建隧道」添加首条转发规则" />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse text-[13px]">
              <thead>
                <tr className="border-b border-[var(--border-subtle)] text-[11px] font-medium text-[var(--text-secondary)] bg-[var(--bg-subtle)]/50">
                  <th className="py-2.5 px-4">名称 / 协议</th>
                  <th className="py-2.5 px-4">{isAdmin ? '目标节点 / 账号' : '目标节点'}</th>
                  <th className="py-2.5 px-4">本地目标</th>
                  <th className="py-2.5 px-4">公网入口</th>
                  <th className="py-2.5 px-4">状态 / 流量</th>
                  <th className="py-2.5 px-4 text-right">启用 / 操作</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[var(--border-subtle)]">
                {tunnels.map((t) => {
                  const endpoint = formatTunnelEndpoint(t);
                  const st = !t.enabled
                    ? { s: 'muted' as const, l: '已停用' }
                    : t.run_status === 'running'
                    ? { s: 'ok' as const, l: '运行中' }
                    : t.run_status === 'connecting'
                    ? { s: 'warn' as const, l: '连接中' }
                    : t.run_status === 'error'
                    ? { s: 'err' as const, l: '异常' }
                    : { s: 'muted' as const, l: '待机' };
                  return (
                    <tr key={t.id} className="hover:bg-[var(--bg-subtle)]/35 transition-colors">
                      <td className="py-3 px-4">
                        <div className="flex items-center gap-2">
                          <ProtoBadge protocol={t.protocol} />
                          <div>
                            <div className="font-medium text-[var(--text-primary)]">{t.name}</div>
                            <div className="font-mono-num text-[11px] text-[var(--text-muted)]">
                              {t.proxy_name}
                              {t.bandwidth_limit_mbps > 0 ? ` · ${t.bandwidth_limit_mbps} Mbps` : ''}
                            </div>
                          </div>
                        </div>
                      </td>
                      <td className="py-3 px-4">
                        <div className="text-[var(--text-primary)]">{t.node?.name || `#${t.node_id}`}</div>
                        {isAdmin && (
                          <button
                            type="button"
                            onClick={() => onSelectUser?.(t.user_id)}
                            className="text-[11px] text-[var(--text-muted)] hover:text-[var(--text-primary)] hover:underline cursor-pointer"
                            title="点击仅查看该用户的隧道"
                          >
                            {t.user?.username || `用户 #${t.user_id}`}
                          </button>
                        )}
                      </td>
                      <td className="py-3 px-4 font-mono-num text-xs text-[var(--text-secondary)]">
                        {t.local_ip}:{t.local_port}
                      </td>
                      <td className="py-3 px-4">
                        <div className="inline-flex items-center gap-1.5 font-mono-num text-xs text-[var(--text-primary)]">
                          <span>{endpoint}</span>
                          <CopyButton text={endpoint} />
                        </div>
                      </td>
                      <td className="py-3 px-4">
                        <div className="flex flex-col items-start gap-1">
                          <StatusBadge status={st.s} label={st.l} />
                          <span className="font-mono-num text-[11px] text-[var(--text-muted)]">
                            {formatBytes(t.traffic_in_bytes + t.traffic_out_bytes)} · {t.cur_conns} 连接
                          </span>
                          {t.last_error && (
                            <span className="text-[11px] text-[var(--status-err)] max-w-[200px] truncate" title={t.last_error}>
                              {t.last_error}
                            </span>
                          )}
                        </div>
                      </td>
                      <td className="py-3 px-4 text-right">
                        <div className="inline-flex items-center gap-2">
                          <Switch checked={t.enabled} onChange={() => handleToggle(t)} />
                          <Button variant="ghost" size="icon" onClick={() => openEdit(t)} title="编辑">
                            <Pencil className="w-3.5 h-3.5" />
                          </Button>
                          <Button variant="ghost" size="icon" onClick={() => handleDelete(t)} title="删除">
                            <Trash2 className="w-3.5 h-3.5 text-[var(--status-err)]" />
                          </Button>
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      <Modal
        open={modalOpen}
        title={editing ? `编辑隧道 · ${editing.name}` : '新建隧道'}
        onClose={() => setModalOpen(false)}
      >
        <form onSubmit={handleSave} className="space-y-4">
          {isAdmin && !editing && users.length > 0 && (
            <Select
              label="归属用户"
              value={form.user_id || user?.id || 0}
              onChange={(e) => setForm({ ...form, user_id: Number(e.target.value) })}
            >
              {users.map((u) => (
                <option key={u.id} value={u.id}>
                  {u.username}
                  {u.id === user?.id ? ' (当前账号)' : ''}
                </option>
              ))}
            </Select>
          )}
          <div className="grid grid-cols-2 gap-3">
            <Input
              label="隧道名称"
              value={form.name}
              onChange={(e) => setForm({ ...form, name: e.target.value })}
              placeholder="如：办公机 SSH / 本地 Web"
              required
            />
            <Select
              label="协议类型"
              value={form.protocol}
              onChange={(e) => setForm({ ...form, protocol: e.target.value as TunnelProtocol })}
            >
              <option value="tcp">TCP</option>
              <option value="udp">UDP</option>
              <option value="http">HTTP (泛子域名)</option>
              <option value="https">HTTPS (泛子域名 SNI)</option>
            </Select>
          </div>

          <Select
            label="目标节点"
            value={form.node_id}
            onChange={(e) => setForm({ ...form, node_id: Number(e.target.value) })}
            required
          >
            {nodes.map((n) => (
              <option key={n.id} value={n.id}>
                {n.name} ({n.status === 'online' ? '在线' : '离线'})
              </option>
            ))}
          </Select>

          <div className="grid grid-cols-2 gap-3">
            <Input
              label="本地地址"
              value={form.local_ip}
              onChange={(e) => setForm({ ...form, local_ip: e.target.value })}
              placeholder="127.0.0.1"
              className="font-mono-num"
              required
            />
            <Input
              label="本地端口"
              type="number"
              min={1}
              max={65535}
              value={form.local_port}
              onChange={(e) => setForm({ ...form, local_port: Number(e.target.value) })}
              className="font-mono-num"
              required
            />
          </div>

          {!isWebProto ? (
            <Input
              label="远程端口（留 0 自动分配）"
              type="number"
              min={0}
              max={65535}
              value={form.remote_port}
              onChange={(e) => setForm({ ...form, remote_port: Number(e.target.value) })}
              className="font-mono-num"
              hint={selectedNode ? `节点允许端口段：${selectedNode.allow_ports}` : undefined}
            />
          ) : (
            <Input
              label="泛子域名前缀（HTTP 与 HTTPS 共用，仅允许出现一次）"
              value={form.subdomain}
              onChange={(e) => setForm({ ...form, subdomain: e.target.value.toLowerCase() })}
              placeholder="如 demo-app"
              className="font-mono-num"
              required
              hint={
                selectedNode?.subdomain_host
                  ? `完整访问域名：${form.subdomain || '<prefix>'}.${selectedNode.subdomain_host}${
                      form.protocol === 'https' ? '（HTTP 将自动重定向至 HTTPS）' : ''
                    }`
                  : '警告：所选节点尚未配置泛域名根'
              }
            />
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
                <div className="flex items-start gap-1.5 text-[11px] text-[var(--status-warn)] bg-[var(--status-warn-bg)] px-2 py-1.5 rounded mt-1">
                  <AlertTriangle className="w-3.5 h-3.5 shrink-0 mt-0.5" />
                  <span>{checkRes.warning}</span>
                </div>
              )}
            </div>
          )}

          <Input
            label="单隧道限速（Mbps，0 表示沿用用户上限）"
            type="number"
            min={0}
            value={form.bandwidth_limit_mbps}
            onChange={(e) => setForm({ ...form, bandwidth_limit_mbps: Number(e.target.value) })}
            className="font-mono-num"
          />

          {err && (
            <div className="px-3 py-2 rounded-lg text-xs bg-[var(--status-err-bg)] text-[var(--status-err)]">
              {err}
            </div>
          )}

          <div className="flex justify-end gap-2 pt-2">
            <Button type="button" variant="secondary" onClick={() => setModalOpen(false)}>
              取消
            </Button>
            <Button
              type="submit"
              disabled={saving || checkingTarget || (checkRes !== null && !checkRes.valid)}
            >
              {saving ? '保存中...' : '保存并热更新'}
            </Button>
          </div>
        </form>
      </Modal>
    </div>
  );
}
