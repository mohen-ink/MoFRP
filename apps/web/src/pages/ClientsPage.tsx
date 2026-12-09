import { useCallback, useEffect, useMemo, useState } from 'react';
import { Monitor, ShieldOff, Trash2, RefreshCw, Pencil } from 'lucide-react';
import { formatTime, type Client } from '@mofrp/shared';
import { useAuth } from '../context/AuthContext';
import { Button, Card, EmptyState, StatusBadge } from '../components/ui';

export function ClientsPage() {
  const { api, user, wsTick } = useAuth();
  const isAdmin = user?.role === 'admin';
  const [clients, setClients] = useState<Client[]>([]);
  const [selectedUserId, setSelectedUserId] = useState<string>('all');

  const load = useCallback(async () => {
    try {
      const res = await api.listClients();
      setClients(res.clients || []);
    } catch {
      // ignore
    }
  }, [api]);

  useEffect(() => {
    load();
  }, [load, wsTick]);

  const userOptions = useMemo(() => {
    if (!isAdmin) return [];
    const map = new Map<number, string>();
    for (const c of clients) {
      if (!map.has(c.user_id)) {
        map.set(c.user_id, c.user?.username || `用户 #${c.user_id}`);
      }
    }
    return Array.from(map.entries()).sort((a, b) => a[0] - b[0]);
  }, [clients, isAdmin]);

  const visibleClients = useMemo(() => {
    if (!isAdmin || selectedUserId === 'all') return clients;
    const uid = Number(selectedUserId);
    return clients.filter((c) => c.user_id === uid);
  }, [clients, isAdmin, selectedUserId]);

  const handleRename = async (c: Client) => {
    const next = prompt('输入新的设备显示名称：', c.name);
    if (!next || next.trim() === c.name) return;
    await api.renameClient(c.id, next.trim());
    await load();
  };

  const handleRevoke = async (c: Client) => {
    if (!confirm(`吊销设备「${c.name}」会话将立即断开其全部隧道，确认继续？`)) return;
    await api.revokeClient(c.id);
    await load();
  };

  const handleDelete = async (c: Client) => {
    if (!confirm(`删除设备「${c.name}」将断开该设备会话（账号下的隧道配置会保留），确认继续？`)) return;
    await api.deleteClient(c.id);
    await load();
  };

  return (
    <div className="space-y-5">
      <div className="flex items-center justify-between gap-3 flex-wrap">
        <div>
          <h2 className="text-lg font-semibold tracking-tight">客户端设备</h2>
          <p className="text-xs text-[var(--text-secondary)] mt-0.5">
            支持 Windows 托盘桌面端与 Linux/NAS 无头 CLI 使用账号密码登录自动绑定，支持随时吊销会话
          </p>
        </div>
        <div className="flex items-center gap-2">
          {isAdmin && userOptions.length > 1 && (
            <select
              value={selectedUserId}
              onChange={(e) => setSelectedUserId(e.target.value)}
              className="h-8 px-2.5 rounded-lg text-xs bg-[var(--bg-surface)] text-[var(--text-primary)] border border-[var(--border-subtle)] focus:outline-none focus:border-[var(--border-strong)] cursor-pointer"
            >
              <option value="all">全部用户 ({clients.length})</option>
              {userOptions.map(([uid, uname]) => (
                <option key={uid} value={String(uid)}>
                  {uname} ({clients.filter((c) => c.user_id === uid).length})
                </option>
              ))}
            </select>
          )}
          <Button variant="secondary" onClick={load}>
            <RefreshCw className="w-3.5 h-3.5" />
            刷新
          </Button>
        </div>
      </div>

      <Card className="overflow-hidden">
        {visibleClients.length === 0 ? (
          <EmptyState
            title="暂无已绑定设备"
            desc="打开 Windows 桌面端或运行 mofrp-client login 使用账号登录即可自动注册设备"
          />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse text-[13px]">
              <thead>
                <tr className="border-b border-[var(--border-subtle)] text-[11px] font-medium text-[var(--text-secondary)] bg-[var(--bg-subtle)]/50">
                  <th className="py-2.5 px-4">设备</th>
                  {isAdmin && <th className="py-2.5 px-4">所属用户</th>}
                  <th className="py-2.5 px-4">系统 / 版本</th>
                  <th className="py-2.5 px-4">最近出口 IP</th>
                  <th className="py-2.5 px-4">状态</th>
                  <th className="py-2.5 px-4">最后心跳</th>
                  <th className="py-2.5 px-4 text-right">操作</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[var(--border-subtle)]">
                {visibleClients.map((c) => {
                  const st =
                    c.status === 'online'
                      ? { s: 'ok' as const, l: '在线' }
                      : c.status === 'grace'
                      ? { s: 'warn' as const, l: '宽限期 (60s)' }
                      : { s: 'muted' as const, l: '离线' };
                  return (
                    <tr key={c.id} className="hover:bg-[var(--bg-subtle)]/35 transition-colors">
                      <td className="py-3 px-4">
                        <div className="flex items-center gap-2.5">
                          <div className="w-7 h-7 rounded-lg bg-[var(--bg-subtle)] flex items-center justify-center text-[var(--text-secondary)]">
                            <Monitor className="w-3.5 h-3.5" />
                          </div>
                          <div>
                            <div className="font-medium text-[var(--text-primary)]">{c.name}</div>
                            <div className="font-mono-num text-[11px] text-[var(--text-muted)]">
                              #{c.id} · {c.device_uid.slice(0, 12)}
                            </div>
                          </div>
                        </div>
                      </td>
                      {isAdmin && (
                        <td className="py-3 px-4">
                          <div className="flex items-center gap-1.5">
                            <span className="font-medium text-[var(--text-primary)]">
                              {c.user?.username || `用户 #${c.user_id}`}
                            </span>
                            {c.user_id === user?.id && (
                              <span className="px-1.5 py-0.5 rounded text-[10px] bg-[var(--bg-subtle)] text-[var(--text-secondary)] border border-[var(--border-subtle)]">
                                我
                              </span>
                            )}
                          </div>
                          <div className="font-mono-num text-[11px] text-[var(--text-muted)]">
                            {c.user?.role === 'admin' ? '管理员' : '成员'} · #{c.user_id}
                          </div>
                        </td>
                      )}
                      <td className="py-3 px-4 font-mono-num text-xs text-[var(--text-secondary)]">
                        {c.os_arch || '—'} ·{' '}
                        {c.version ? (c.version.startsWith('v') ? c.version : `v${c.version}`) : '—'}
                      </td>
                      <td className="py-3 px-4 font-mono-num text-xs text-[var(--text-secondary)]">
                        {c.last_ip || '—'}
                      </td>
                      <td className="py-3 px-4">
                        <StatusBadge status={st.s} label={st.l} />
                      </td>
                      <td className="py-3 px-4 font-mono-num text-xs text-[var(--text-muted)]">
                        {formatTime(c.last_seen_at)}
                      </td>
                      <td className="py-3 px-4 text-right">
                        <div className="inline-flex items-center gap-1">
                          <Button variant="ghost" size="icon" onClick={() => handleRename(c)} title="重命名">
                            <Pencil className="w-3.5 h-3.5" />
                          </Button>
                          <Button variant="ghost" size="icon" onClick={() => handleRevoke(c)} title="吊销会话并强制踢线">
                            <ShieldOff className="w-3.5 h-3.5 text-[var(--status-warn)]" />
                          </Button>
                          <Button variant="ghost" size="icon" onClick={() => handleDelete(c)} title="删除设备">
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
    </div>
  );
}
