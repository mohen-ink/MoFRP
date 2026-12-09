import React, { useCallback, useEffect, useState } from 'react';
import { Plus, PlusCircle, Pencil, Trash2, RotateCcw, Ticket, KeyRound, Terminal } from 'lucide-react';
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
  const { api, user: currentUser, setSession, refreshUser } = useAuth();
  const [tab, setTab] = useState<'users' | 'invites'>('users');
  const [users, setUsers] = useState<User[]>([]);
  const [invites, setInvites] = useState<InviteCode[]>([]);
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<User | null>(null);
  const [err, setErr] = useState('');
  const [actionErr, setActionErr] = useState('');
  const [launchModal, setLaunchModal] = useState<{
    user: User;
    code: string;
    masterUrl: string;
    loading: boolean;
    error: string;
  } | null>(null);
  const [trafficModal, setTrafficModal] = useState<{
    user: User;
    deltaGb: string;
    saving: boolean;
    error: string;
  } | null>(null);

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
    const trimmedUsername = form.username.trim();
    if (trimmedUsername.length < 3 || trimmedUsername.length > 32) {
      setErr('用户名长度需为 3-32 个字符');
      return;
    }
    try {
      if (editing) {
        const res = await api.updateUser(editing.id, {
          username: trimmedUsername,
          password: form.password || undefined,
          role: form.role,
          status: form.status,
          max_tunnels: form.max_tunnels,
          max_bandwidth_mbps: form.max_bandwidth_mbps,
          traffic_quota_bytes: quotaBytes,
        });
        if (editing.id === currentUser?.id) {
          if (res.token) {
            setSession(res.token, res.user);
          } else {
            await refreshUser();
          }
        }
      } else {
        await api.createUser({
          username: trimmedUsername,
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

  const activeAdminCount = users.filter((u) => u.role === 'admin' && u.status === 'active').length;
  const isEditingSelf = !!editing && editing.id === currentUser?.id;
  const isLastActiveAdmin =
    !!editing && editing.role === 'admin' && editing.status === 'active' && activeAdminCount <= 1;
  const lockAdminControls = isEditingSelf || isLastActiveAdmin;

  const handleCreateInvite = async () => {
    await api.createInvite(5, 168);
    await load();
  };

  const openLaunchCode = async (u: User, customMasterUrl?: string) => {
    setLaunchModal({
      user: u,
      code: '',
      masterUrl: customMasterUrl || '',
      loading: true,
      error: '',
    });
    try {
      const res = await api.generateUserLaunchCode(u.id, customMasterUrl?.trim() || undefined);
      setLaunchModal({
        user: u,
        code: res.launch_code,
        masterUrl: res.master_url,
        loading: false,
        error: '',
      });
    } catch (e: any) {
      setLaunchModal({
        user: u,
        code: '',
        masterUrl: customMasterUrl || window.location.origin,
        loading: false,
        error: e?.message || '生成启动码失败',
      });
    }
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

      {actionErr && (
        <div className="px-3.5 py-2.5 rounded-lg text-xs bg-[var(--status-err-bg)] text-[var(--status-err)]">
          {actionErr}
        </div>
      )}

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
                {users.map((u) => {
                  const isSelf = u.id === currentUser?.id;
                  const isOnlyActiveAdmin =
                    u.role === 'admin' && u.status === 'active' && activeAdminCount <= 1;
                  const cannotDelete = isSelf || isOnlyActiveAdmin;
                  return (
                    <tr key={u.id} className="hover:bg-[var(--bg-subtle)]/35">
                      <td className="py-3 px-4">
                        <div className="flex items-center gap-1.5 font-medium text-[var(--text-primary)]">
                          <span>{u.username}</span>
                          {isSelf && (
                            <span className="px-1.5 py-0.5 rounded text-[10px] font-normal bg-[var(--bg-subtle)] text-[var(--text-secondary)] border border-[var(--border-subtle)]">
                              当前
                            </span>
                          )}
                        </div>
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
                            title="生成一键启动码"
                            onClick={() => openLaunchCode(u)}
                          >
                            <KeyRound className="w-3.5 h-3.5" />
                          </Button>
                          <Button
                            variant="ghost"
                            size="icon"
                            title="增加流量配额"
                            onClick={() =>
                              setTrafficModal({
                                user: u,
                                deltaGb: '50',
                                saving: false,
                                error: '',
                              })
                            }
                          >
                            <PlusCircle className="w-3.5 h-3.5 text-[var(--status-ok)]" />
                          </Button>
                          <Button
                            variant="ghost"
                            size="icon"
                            title="清零已用流量"
                            onClick={async () => {
                              setActionErr('');
                              try {
                                await api.resetUserTraffic(u.id);
                                await load();
                              } catch (e: any) {
                                setActionErr(e?.message || '操作失败');
                              }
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
                            disabled={cannotDelete}
                            title={
                              isSelf
                                ? '不可删除当前登录账号'
                                : isOnlyActiveAdmin
                                ? '系统至少需保留一名管理员'
                                : '删除'
                            }
                            onClick={async () => {
                              if (!confirm(`确定删除用户 ${u.username} 及其全部资源吗？`)) return;
                              setActionErr('');
                              try {
                                await api.deleteUser(u.id);
                                await load();
                              } catch (e: any) {
                                setActionErr(e?.message || '删除失败');
                              }
                            }}
                          >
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

      <Modal
        open={!!launchModal}
        title={launchModal ? `一键启动码 · ${launchModal.user.username}` : '一键启动码'}
        onClose={() => setLaunchModal(null)}
        width="max-w-xl"
      >
        {launchModal && (
          <div className="space-y-4">
            <p className="text-xs text-[var(--text-secondary)] leading-relaxed">
              此启动码已包含管理服务器地址与账号凭证（Base64 编码），粘贴至桌面客户端首页即可一键登录账号，无需输入服务器和密码。重新生成将使该账号旧启动码立即失效。
            </p>

            <div className="flex items-end gap-2">
              <div className="flex-1">
                <Input
                  label="编码写入的 Master 地址"
                  value={launchModal.masterUrl}
                  onChange={(e) =>
                    setLaunchModal({ ...launchModal, masterUrl: e.target.value })
                  }
                  placeholder={window.location.origin}
                  className="font-mono-num"
                />
              </div>
              <Button
                type="button"
                variant="secondary"
                disabled={launchModal.loading}
                onClick={() => openLaunchCode(launchModal.user, launchModal.masterUrl)}
              >
                {launchModal.loading ? '生成中...' : '重新生成'}
              </Button>
            </div>

            {launchModal.error && (
              <div className="px-3 py-2 rounded-lg text-xs bg-[var(--status-err-bg)] text-[var(--status-err)]">
                {launchModal.error}
              </div>
            )}

            {launchModal.code && (
              <>
                <div className="p-3.5 rounded-lg bg-[var(--bg-subtle)] border border-[var(--border-subtle)] space-y-2">
                  <div className="flex items-center justify-between">
                    <span className="inline-flex items-center gap-1.5 text-[11px] font-medium text-[var(--text-primary)]">
                      <KeyRound className="w-3.5 h-3.5" />
                      一键启动码（桌面端 / 客户端通用）
                    </span>
                    <CopyButton text={launchModal.code} label="复制启动码" />
                  </div>
                  <pre className="font-mono-num text-xs text-[var(--text-primary)] whitespace-pre-wrap break-all m-0 select-all">
                    {launchModal.code}
                  </pre>
                </div>

                <div className="p-3 rounded-lg border border-[var(--border-subtle)] space-y-2">
                  <div className="flex items-center justify-between">
                    <span className="inline-flex items-center gap-1.5 text-[11px] font-medium text-[var(--text-secondary)]">
                      <Terminal className="w-3.5 h-3.5" />
                      无头 CLI 一键启动命令
                    </span>
                    <CopyButton
                      text={`./mofrp-client run --code ${launchModal.code}`}
                      label="复制命令"
                    />
                  </div>
                  <pre className="font-mono-num text-[11px] text-[var(--text-secondary)] whitespace-pre-wrap break-all m-0">
                    {`./mofrp-client run --code ${launchModal.code}`}
                  </pre>
                </div>
              </>
            )}

            <div className="flex justify-end pt-1">
              <Button type="button" onClick={() => setLaunchModal(null)}>
                完成
              </Button>
            </div>
          </div>
        )}
      </Modal>

      <Modal
        open={!!trafficModal}
        title={trafficModal ? `手动增加流量 · ${trafficModal.user.username}` : '手动增加流量'}
        onClose={() => setTrafficModal(null)}
        width="max-w-md"
      >
        {trafficModal && (() => {
          const parsedGb = Number(trafficModal.deltaGb);
          const validDelta = Number.isFinite(parsedGb) && parsedGb > 0;
          const deltaBytes = validDelta ? Math.round(parsedGb * 1024 * 1024 * 1024) : 0;
          const nextQuota = trafficModal.user.traffic_quota_bytes + deltaBytes;
          const handleAddTraffic = async (e: React.FormEvent) => {
            e.preventDefault();
            if (!validDelta) {
              setTrafficModal({ ...trafficModal, error: '请输入大于 0 的流量数值（GB）' });
              return;
            }
            setTrafficModal({ ...trafficModal, saving: true, error: '' });
            try {
              await api.addUserTraffic(trafficModal.user.id, deltaBytes);
              setTrafficModal(null);
              await load();
            } catch (err: any) {
              setTrafficModal({
                ...trafficModal,
                saving: false,
                error: err?.message || '增加流量失败',
              });
            }
          };
          return (
            <form onSubmit={handleAddTraffic} className="space-y-4">
              <div className="p-3 rounded-lg bg-[var(--bg-subtle)] border border-[var(--border-subtle)] text-xs space-y-1">
                <div className="flex items-center justify-between">
                  <span className="text-[var(--text-secondary)]">当前已用 / 配额</span>
                  <span className="font-mono-num text-[var(--text-primary)]">
                    {formatBytes(trafficModal.user.traffic_used_bytes)} /{' '}
                    {trafficModal.user.traffic_quota_bytes > 0
                      ? formatBytes(trafficModal.user.traffic_quota_bytes)
                      : '不限'}
                  </span>
                </div>
                {validDelta && (
                  <div className="flex items-center justify-between">
                    <span className="text-[var(--text-secondary)]">增加后新配额</span>
                    <span className="font-mono-num font-medium text-[var(--status-ok)]">
                      {formatBytes(nextQuota)}
                    </span>
                  </div>
                )}
              </div>

              {trafficModal.user.traffic_quota_bytes === 0 && (
                <div className="px-3 py-2 rounded-lg text-[11px] bg-[var(--status-warn-bg)] text-[var(--status-warn)]">
                  提示：该用户当前配额为“不限（0）”，手动增加流量后会将其总配额设为所增数值。
                </div>
              )}

              <div className="space-y-1.5">
                <div className="text-xs font-medium text-[var(--text-secondary)]">快捷档位</div>
                <div className="grid grid-cols-4 gap-2">
                  {[10, 50, 100, 500].map((gb) => (
                    <button
                      key={gb}
                      type="button"
                      onClick={() => setTrafficModal({ ...trafficModal, deltaGb: String(gb), error: '' })}
                      className={`h-8 rounded-lg text-xs font-mono-num border transition-colors cursor-pointer ${
                        trafficModal.deltaGb === String(gb)
                          ? 'bg-[var(--accent-primary)] text-[var(--accent-primary-fg)] border-transparent'
                          : 'bg-[var(--bg-surface)] text-[var(--text-primary)] border-[var(--border-subtle)] hover:bg-[var(--bg-subtle)]'
                      }`}
                    >
                      +{gb} GB
                    </button>
                  ))}
                </div>
              </div>

              <Input
                label="增加流量（GB，支持小数）"
                type="number"
                step="any"
                min={0.01}
                value={trafficModal.deltaGb}
                onChange={(e) => setTrafficModal({ ...trafficModal, deltaGb: e.target.value, error: '' })}
                className="font-mono-num"
                required
              />

              {trafficModal.error && (
                <div className="px-3 py-2 rounded-lg text-xs bg-[var(--status-err-bg)] text-[var(--status-err)]">
                  {trafficModal.error}
                </div>
              )}

              <div className="flex justify-end gap-2 pt-1">
                <Button type="button" variant="secondary" onClick={() => setTrafficModal(null)}>
                  取消
                </Button>
                <Button type="submit" disabled={trafficModal.saving || !validDelta}>
                  {trafficModal.saving ? '提交中...' : '确认增加'}
                </Button>
              </div>
            </form>
          );
        })()}
      </Modal>

            <Modal open={modalOpen} title={editing ? `编辑用户 · ${editing.username}` : '新建成员'} onClose={() => setModalOpen(false)}>
        <form onSubmit={handleSave} className="space-y-4">
          <Input
            label="用户名（3-32 位字符）"
            value={form.username}
            onChange={(e) => setForm({ ...form, username: e.target.value })}
            minLength={3}
            maxLength={32}
            required
          />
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
              disabled={lockAdminControls}
              hint={
                isEditingSelf
                  ? '不可修改当前登录管理员的角色'
                  : isLastActiveAdmin
                  ? '系统至少需保留一名启用状态的管理员'
                  : undefined
              }
              onChange={(e) => setForm({ ...form, role: e.target.value as 'admin' | 'user' })}
            >
              <option value="user">普通成员</option>
              <option value="admin">管理员</option>
            </Select>
            {editing && (
              <Select
                label="账号状态"
                value={form.status}
                disabled={lockAdminControls}
                hint={
                  isEditingSelf
                    ? '不可禁用当前登录账号'
                    : isLastActiveAdmin
                    ? '不可禁用最后一名管理员'
                    : undefined
                }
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
