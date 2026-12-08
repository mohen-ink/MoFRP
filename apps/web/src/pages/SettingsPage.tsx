import React, { useCallback, useEffect, useState } from 'react';
import { formatTime, type AuditLog, type SystemSettings } from '@mofrp/shared';
import { useAuth } from '../context/AuthContext';
import { Button, Card, Input, Select } from '../components/ui';

export function SettingsPage() {
  const { api } = useAuth();
  const [settings, setSettings] = useState<SystemSettings | null>(null);
  const [logs, setLogs] = useState<AuditLog[]>([]);
  const [savedMsg, setSavedMsg] = useState('');

  const load = useCallback(async () => {
    const [sRes, lRes] = await Promise.all([api.getSettings(), api.listAuditLogs()]);
    setSettings(sRes.settings);
    setLogs(lRes.logs || []);
  }, [api]);

  useEffect(() => {
    load().catch(() => {});
  }, [load]);

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!settings) return;
    await api.updateSettings(settings);
    setSavedMsg('设置已保存');
    setTimeout(() => setSavedMsg(''), 2000);
    await load();
  };

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-lg font-semibold tracking-tight">系统设置与审计</h2>
        <p className="text-xs text-[var(--text-secondary)] mt-0.5">
          控制注册策略、默认配额与安全审计记录
        </p>
      </div>

      {settings && (
        <Card className="p-5">
          <form onSubmit={handleSave} className="space-y-4">
            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <Input
                label="站点名称"
                value={settings.site_name}
                onChange={(e) => setSettings({ ...settings, site_name: e.target.value })}
              />
              <Select
                label="新用户注册策略"
                value={settings.registration_mode}
                onChange={(e) =>
                  setSettings({
                    ...settings,
                    registration_mode: e.target.value as 'closed' | 'invite' | 'open',
                  })
                }
              >
                <option value="closed">关闭注册（仅管理员建号 · 适合团队内部）</option>
                <option value="invite">邀请码注册（半公开）</option>
                <option value="open">自由开放注册（公开模式）</option>
              </Select>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
              <Input
                label="新用户默认隧道上限"
                type="number"
                min={0}
                value={settings.default_max_tunnels}
                onChange={(e) =>
                  setSettings({ ...settings, default_max_tunnels: Number(e.target.value) })
                }
                className="font-mono-num"
              />
              <Input
                label="默认带宽上限 (Mbps)"
                type="number"
                min={0}
                value={settings.default_max_bandwidth_mbps}
                onChange={(e) =>
                  setSettings({ ...settings, default_max_bandwidth_mbps: Number(e.target.value) })
                }
                className="font-mono-num"
              />
              <Input
                label="默认流量配额 (GB)"
                type="number"
                min={0}
                value={settings.default_traffic_quota_gb}
                onChange={(e) =>
                  setSettings({ ...settings, default_traffic_quota_gb: Number(e.target.value) })
                }
                className="font-mono-num"
              />
            </div>

            <Input
              label="保留泛子域名黑名单（逗号分隔）"
              value={settings.reserved_subdomains}
              onChange={(e) => setSettings({ ...settings, reserved_subdomains: e.target.value })}
              className="font-mono-num"
            />

            <div className="flex items-center justify-between pt-2">
              <span className="text-xs text-[var(--status-ok)]">{savedMsg}</span>
              <Button type="submit">保存设置</Button>
            </div>
          </form>
        </Card>
      )}

      <Card className="overflow-hidden">
        <div className="px-5 py-3.5 border-b border-[var(--border-subtle)] flex items-center justify-between">
          <h3 className="text-sm font-medium">安全与操作审计日志（最近 200 条）</h3>
        </div>
        <div className="overflow-x-auto max-h-[380px] overflow-y-auto">
          <table className="w-full text-left border-collapse text-xs">
            <thead>
              <tr className="border-b border-[var(--border-subtle)] text-[11px] font-medium text-[var(--text-secondary)] bg-[var(--bg-subtle)]/50">
                <th className="py-2 px-4">时间</th>
                <th className="py-2 px-4">操作者</th>
                <th className="py-2 px-4">动作</th>
                <th className="py-2 px-4">目标</th>
                <th className="py-2 px-4">详情</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-[var(--border-subtle)] font-mono-num">
              {logs.map((l) => (
                <tr key={l.id}>
                  <td className="py-2 px-4 text-[var(--text-muted)] whitespace-nowrap">
                    {formatTime(l.created_at)}
                  </td>
                  <td className="py-2 px-4 text-[var(--text-primary)]">{l.actor_name || '—'}</td>
                  <td className="py-2 px-4">
                    <span
                      className={
                        l.action.startsWith('security.') || l.action.startsWith('quota.')
                          ? 'text-[var(--status-err)]'
                          : 'text-[var(--text-primary)]'
                      }
                    >
                      {l.action}
                    </span>
                  </td>
                  <td className="py-2 px-4 text-[var(--text-secondary)]">{l.target}</td>
                  <td className="py-2 px-4 text-[var(--text-muted)]">{l.detail}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Card>
    </div>
  );
}
