import React, { useCallback, useEffect, useState } from 'react';
import { Plus, Pencil, Trash2, RefreshCw } from 'lucide-react';
import {
  formatBytes,
  formatTunnelEndpoint,
  type Client,
  type Node,
  type Tunnel,
  type TunnelPayload,
  type TunnelProtocol,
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

export function TunnelsPage() {
  const { api, wsTick } = useAuth();
  const [tunnels, setTunnels] = useState<Tunnel[]>([]);
  const [nodes, setNodes] = useState<Node[]>([]);
  const [clients, setClients] = useState<Client[]>([]);
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<Tunnel | null>(null);
  const [err, setErr] = useState('');
  const [saving, setSaving] = useState(false);

  const [form, setForm] = useState<TunnelPayload>({
    client_id: 0,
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
      const [tRes, nRes, cRes] = await Promise.all([
        api.listTunnels(),
        api.listNodes(),
        api.listClients(),
      ]);
      setTunnels(tRes.tunnels || []);
      setNodes(nRes.nodes || []);
      setClients(cRes.clients || []);
    } catch {
      // ignore transient errors
    }
  }, [api]);

  useEffect(() => {
    load();
  }, [load, wsTick]);

  const openCreate = () => {
    setEditing(null);
    setErr('');
    setForm({
      client_id: clients[0]?.id || 0,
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
    setForm({
      client_id: t.client_id,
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

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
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
    } catch (e: any) {
      alert(e?.message || '切换失败');
    }
  };

  const handleDelete = async (t: Tunnel) => {
    if (!confirm(`确定删除隧道「${t.name}」吗？`)) return;
    await api.deleteTunnel(t.id);
    await load();
  };

  const selectedNode = nodes.find((n) => n.id === Number(form.node_id));
  const isWebProto = form.protocol === 'http' || form.protocol === 'https';

  return (
    <div className="space-y-5">
      <div className="flex items-center justify-between gap-3">
        <div>
          <h2 className="text-lg font-semibold tracking-tight">隧道管理</h2>
          <p className="text-xs text-[var(--text-secondary)] mt-0.5">
            变更实时推送至在线客户端内存热更新，无需重启或配置文件
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Button variant="secondary" onClick={load}>
            <RefreshCw className="w-3.5 h-3.5" />
            刷新
          </Button>
          <Button onClick={openCreate} disabled={nodes.length === 0 || clients.length === 0}>
            <Plus className="w-3.5 h-3.5" />
            新建隧道
          </Button>
        </div>
      </div>

      {(nodes.length === 0 || clients.length === 0) && (
        <div className="px-4 py-3 rounded-xl text-xs bg-[var(--bg-subtle)] text-[var(--text-secondary)] border border-[var(--border-subtle)]">
          创建隧道前请先确保已有可用节点，且至少有一台设备已通过客户端登录绑定。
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
                  <th className="py-2.5 px-4">节点 / 设备</th>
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
                        <div className="text-[11px] text-[var(--text-muted)]">
                          {t.client?.name || `设备 #${t.client_id}`}
                        </div>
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

          <div className="grid grid-cols-2 gap-3">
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
            <Select
              label="运行客户端"
              value={form.client_id}
              onChange={(e) => setForm({ ...form, client_id: Number(e.target.value) })}
              required
            >
              {clients.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name} (#{c.id})
                </option>
              ))}
            </Select>
          </div>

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
              label="泛子域名前缀"
              value={form.subdomain}
              onChange={(e) => setForm({ ...form, subdomain: e.target.value.toLowerCase() })}
              placeholder="如 demo-app"
              className="font-mono-num"
              required
              hint={
                selectedNode?.subdomain_host
                  ? `完整访问域名：${form.subdomain || '<prefix>'}.${selectedNode.subdomain_host}`
                  : '警告：所选节点尚未配置泛域名根'
              }
            />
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
            <Button type="submit" disabled={saving}>
              {saving ? '保存中...' : '保存并热更新'}
            </Button>
          </div>
        </form>
      </Modal>
    </div>
  );
}
