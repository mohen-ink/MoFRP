import React, { useCallback, useEffect, useState } from 'react';
import { Plus, Pencil, Trash2, RotateCcw, Ticket } from 'lucide-react';
import { formatBytes, formatTime, type InviteCode, type User } from '@mofrp/shared';
import { useAuth } from '../context/AuthContext';
import {
  Button,
  Card,
  CopyButton,
  EmptyState,
  Input,
  Modal,
  Select,
  StatusBadge,
} from '../components/ui';

export function UsersPage() {
  const { api } = useAuth();
  const [tab, setTab] = useState<'users' | 'invites'>('users');
  const [users, setUsers] = useState<User[]>([]);
  const [invites, setInvites] = useState<InviteCode[]>([]);
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<User | null>(null);
  const [err, setErr] = useState('');

  const [form, setForm] = useState({
    username: '',
    password: '',
    role: 'user' as 'admin' | 'user',
    status: 'active' as 'active' | 'disabled',
    max_tunnels: 10,
    max_bandwidth_mbps: 20,
    traffic_quota_gb: 100,
  });

  const load = useCallback(async () => {
    const [uRes, iRes] = await Promise.all([api.listUsers(), api.listInvites()]);
    setUsers(uRes.users || []);
    setInvites(iRes.invites || []);
  }, [api]);

  useEffect(() => {
    load().catch(() => {});
  }, [load]);

  const openCreate = () => {
    setEditing(null);
    setErr('');
    setForm({
      username: '',
      password: '',
      role: 'user',
      status: 'active',
      max_tunnels: 10,
      max_bandwidth_mbps: 20,
      traffic_quota_gb: 100,
    });
    setModalOpen(true);
  };

  const openEdit = (u: User) => {
    setEditing(u);
    setErr('');
    setForm({
      username: u.username,
      password: '',
      role: u.role,
      status: u.status,
      max_tunnels: u.max_tunnels,
      max_bandwidth_mbps: u.max_bandwidth_mbps,
      traffic_quota_gb: Math.round(u.traffic_quota_bytes / (1024 * 1024 * 1024)),
    });
    setModalOpen(true);
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setErr('');
    const quotaBytes = Math.max(0, form.traffic_quota_gb) * 1024 * 1024 * 1024;
    try {
      if (editing) {
        await api.updateUser(editing.id, {
          password: form.password || undefined,
          role: form.role,
          status: form.status,
          max_tunnels: form.max_tunnels,
          max_bandwidth_mbps: form.max_bandwidth_mbps,
          traffic_quota_bytes: quotaBytes,
        });
      } else {
        await api.createUser({
          username: form.username,
          password: form.password,
          role: form.role,
          max_tunnels: form.max_tunnels,
          max_bandwidth_mbps: form.max_bandwidth_mbps,
          traffic_quota_bytes: quotaBytes,
        });
      }
      setModalOpen(false);
      await load();
    } catch (e: any) {
      setErr(e?.message || '操作失败');
    }
  };

  const handleCreateInvite = async () => {
    await api.createInvite(5, 168);
    await load();
  };

  return (
    <div className="space-y-5">
      <div className="flex items-center justify-between gap-3">
        <div>
          <h2 className="text-lg font-semibold tracking-tight">成员与配额</h2>
          <p className="text-xs text-[var(--text-secondary)] mt-0.5">
            管理团队成员、隧道数/带宽/流量上限与邀请码
          </p>
        </div>
        <div className="flex items-center gap-2">
          <div className="inline-flex p-0.5 rounded-lg bg-[var(--bg-subtle)] border border-[var(--border-subtle)] text-xs">
            <button
              onClick={() => setTab('users')}
              className={`px-3 py-1 rounded-md cursor-pointer transition-colors ${
                tab === 'users'
                  ? 'bg-[var(--bg-surface)] text-[var(--text-primary)] font-medium'
                  : 'text-[var(--text-secondary)]'
              }`}
            >
              用户列表
            </button>
            <button
              onClick={() => setTab('invites')}
              className={`px-3 py-1 rounded-md cursor-pointer transition-colors ${
                tab === 'invites'
                  ? 'bg-[var(--bg-surface)] text-[var(--text-primary)] font-medium'
                  : 'text-[var(--text-secondary)]'
              }`}
            >
              邀请码
            </button>
          </div>
          {tab === 'users' ? (
            <Button onClick={openCreate}>
              <Plus className="w-3.5 h-3.5" />
              新建成员
            </Button>
          ) : (
            <Button onClick={handleCreateInvite}>
              <Ticket className="w-3.5 h-3.5" />
              生成邀请码
            </Button>
          )}
        </div>
      </div>

      {tab === 'users' ? (
        <Card className="overflow-hidden">
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse text-[13px]">
              <thead>
                <tr className="border-b border-[var(--border-subtle)] text-[11px] font-medium text-[var(--text-secondary)] bg-[var(--bg-subtle)]/50">
                  <th className="py-2.5 px-4">用户 / 角色</th>
                  <th className="py-2.5 px-4">状态</th>
                  <th className="py-2.5 px-4">隧道上限</th>
                  <th className="py-2.5 px-4">带宽上限</th>
                  <th className="py-2.5 px-4">已用 / 流量配额</th>
                  <th className="py-2.5 px-4 text-right">操作</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[var(--border-subtle)]">
                {users.map((u) => (
                  <tr key={u.id} className="hover:bg-[var(--bg-subtle)]/35">
                    <td className="py-3 px-4">
                      <div className="font-medium text-[var(--text-primary)]">{u.username}</div>
                      <div className="text-[11px] text-[var(--text-muted)]">
                        {u.role === 'admin' ? '管理员' : '成员'} · #{u.id}
                      </div>
                    </td>
                    <td className="py-3 px-4">
                      <StatusBadge
                        status={u.status === 'active' ? 'ok' : 'err'}
                        label={u.status === 'active' ? '正常' : '已禁用'}
                      />
                    </td>
                    <td className="py-3 px-4 font-mono-num text-xs">
                      {u.max_tunnels > 0 ? `${u.max_tunnels} 条` : '不限'}
                    </td>
                    <td className="py-3 px-4 font-mono-num text-xs">
                      {u.max_bandwidth_mbps > 0 ? `${u.max_bandwidth_mbps} Mbps` : '不限'}
                    </td>
                    <td className="py-3 px-4 font-mono-num text-xs text-[var(--text-secondary)]">
                      {formatBytes(u.traffic_used_bytes)} /{' '}
                      {u.traffic_quota_bytes > 0 ? formatBytes(u.traffic_quota_bytes) : '不限'}
                    </td>
                    <td className="py-3 px-4 text-right">
                      <div className="inline-flex items-center gap-1">
                        <Button
                          variant="ghost"
                          size="icon"
                          title="清零已用流量"
                          onClick={async () => {
                            await api.resetUserTraffic(u.id);
                            await load();
                          }}
                        >
                          <RotateCcw className="w-3.5 h-3.5" />
                        </Button>
                        <Button variant="ghost" size="icon" title="编辑" onClick={() => openEdit(u)}>
                          <Pencil className="w-3.5 h-3.5" />
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon"
                          title="删除"
                          onClick={async () => {
                            if (!confirm(`确定删除用户 ${u.username} 及其全部资源吗？`)) return;
                            await api.deleteUser(u.id);
                            await load();
                          }}
                        >
                          <Trash2 className="w-3.5 h-3.5 text-[var(--status-err)]" />
                        </Button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Card>
      ) : (
        <Card className="overflow-hidden">
          {invites.length === 0 ? (
            <EmptyState title="暂无邀请码" desc="可在「系统设置」切换为邀请码注册后发放使用" />
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-left border-collapse text-[13px]">
                <thead>
                  <tr className="border-b border-[var(--border-subtle)] text-[11px] font-medium text-[var(--text-secondary)] bg-[var(--bg-subtle)]/50">
                    <th className="py-2.5 px-4">邀请码</th>
                    <th className="py-2.5 px-4">已用 / 上限</th>
                    <th className="py-2.5 px-4">过期时间</th>
                    <th className="py-2.5 px-4 text-right">操作</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-[var(--border-subtle)]">
                  {invites.map((inv) => (
                    <tr key={inv.id}>
                      <td className="py-3 px-4 font-mono-num font-medium">
                        <div className="inline-flex items-center gap-2">
                          <span>{inv.code}</span>
                          <CopyButton text={inv.code} />
                        </div>
                      </td>
                      <td className="py-3 px-4 font-mono-num text-xs">
                        {inv.used_count} / {inv.max_uses}
                      </td>
                      <td className="py-3 px-4 font-mono-num text-xs text-[var(--text-muted)]">
                        {formatTime(inv.expires_at)}
                      </td>
                      <td className="py-3 px-4 text-right">
                        <Button
                          variant="ghost"
                          size="icon"
                          onClick={async () => {
                            await api.deleteInvite(inv.id);
                            await load();
                          }}
                        >
                          <Trash2 className="w-3.5 h-3.5 text-[var(--status-err)]" />
                        </Button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </Card>
      )}

      <Modal open={modalOpen} title={editing ? `编辑用户 · ${editing.username}` : '新建成员'} onClose={() => setModalOpen(false)}>
        <form onSubmit={handleSave} className="space-y-4">
          {!editing && (
            <Input
              label="用户名"
              value={form.username}
              onChange={(e) => setForm({ ...form, username: e.target.value })}
              required
            />
          )}
          <Input
            label={editing ? '重置密码（留空不修改）' : '初始密码'}
            type="password"
            value={form.password}
            onChange={(e) => setForm({ ...form, password: e.target.value })}
            required={!editing}
          />
          <div className="grid grid-cols-2 gap-3">
            <Select
              label="角色"
              value={form.role}
              onChange={(e) => setForm({ ...form, role: e.target.value as 'admin' | 'user' })}
            >
              <option value="user">普通成员</option>
              <option value="admin">管理员</option>
            </Select>
            {editing && (
              <Select
                label="账号状态"
                value={form.status}
                onChange={(e) => setForm({ ...form, status: e.target.value as 'active' | 'disabled' })}
              >
                <option value="active">正常</option>
                <option value="disabled">禁用（立即踢线）</option>
              </Select>
            )}
          </div>
          <div className="grid grid-cols-3 gap-3">
            <Input
              label="隧道上限 (0=不限)"
              type="number"
              min={0}
              value={form.max_tunnels}
              onChange={(e) => setForm({ ...form, max_tunnels: Number(e.target.value) })}
              className="font-mono-num"
            />
            <Input
              label="带宽 Mbps (0=不限)"
              type="number"
              min={0}
              value={form.max_bandwidth_mbps}
              onChange={(e) => setForm({ ...form, max_bandwidth_mbps: Number(e.target.value) })}
              className="font-mono-num"
            />
            <Input
              label="流量 GB (0=不限)"
              type="number"
              min={0}
              value={form.traffic_quota_gb}
              onChange={(e) => setForm({ ...form, traffic_quota_gb: Number(e.target.value) })}
              className="font-mono-num"
            />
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
            <Button type="submit">保存</Button>
          </div>
        </form>
      </Modal>
    </div>
  );
}
