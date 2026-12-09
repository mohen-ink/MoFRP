import React, { useCallback, useEffect, useState } from 'react';
import { RefreshCw, Download, ArrowUpCircle, PackageCheck, ExternalLink } from 'lucide-react';
import {
  formatBytes,
  formatTime,
  type AuditLog,
  type DownloadItem,
  type SystemSettings,
  type SystemVersionInfo,
  type UpdateCheckResult,
} from '@mofrp/shared';
import { useAuth } from '../context/AuthContext';
import { Button, Card, CopyButton, Input, Select, StatusBadge, Switch } from '../components/ui';

export function SettingsPage() {
  const { api } = useAuth();
  const [settings, setSettings] = useState<SystemSettings | null>(null);
  const [logs, setLogs] = useState<AuditLog[]>([]);
  const [savedMsg, setSavedMsg] = useState('');
  const [savedErr, setSavedErr] = useState('');
  const [savingUpdateCfg, setSavingUpdateCfg] = useState(false);

  // Version & Downloads state
  const [verInfo, setVerInfo] = useState<SystemVersionInfo | null>(null);
  const [checkRes, setCheckRes] = useState<UpdateCheckResult | null>(null);
  const [checking, setChecking] = useState(false);
  const [syncing, setSyncing] = useState(false);
  const [updatingMaster, setUpdatingMaster] = useState(false);
  const [updateBanner, setUpdateBanner] = useState<{ type: 'ok' | 'err'; text: string } | null>(null);

  const load = useCallback(async () => {
    const [sRes, lRes, vRes] = await Promise.all([
      api.getSettings(),
      api.listAuditLogs(),
      api.getSystemVersion(),
    ]);
    setSettings(sRes.settings);
    setLogs(lRes.logs || []);
    setVerInfo(vRes);
  }, [api]);

  useEffect(() => {
    load().catch(() => {});
  }, [load]);

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!settings) return;
    setSavedErr('');
    setSavedMsg('');
    try {
      await api.updateSettings(settings);
      setSavedMsg('设置已保存');
      setTimeout(() => setSavedMsg(''), 2000);
      await load();
    } catch (e: any) {
      setSavedErr(e?.message || '保存失败');
    }
  };

  const handleSaveUpdateConfig = async () => {
    if (!settings) return;
    setSavingUpdateCfg(true);
    setUpdateBanner(null);
    try {
      await api.updateSettings({
        use_github_mirror: settings.use_github_mirror,
        github_mirror: settings.github_mirror,
        update_proxy_url: settings.update_proxy_url,
        download_base_url: settings.download_base_url,
      });
      setUpdateBanner({ type: 'ok', text: '更新源与代理配置已保存' });
      await load();
    } catch (e: any) {
      setUpdateBanner({ type: 'err', text: `保存更新配置失败：${e?.message || '未知错误'}` });
    } finally {
      setSavingUpdateCfg(false);
    }
  };

  const handleCheckUpdate = async () => {
    setChecking(true);
    setUpdateBanner(null);
    try {
      const res = await api.checkUpdate(
        settings?.use_github_mirror,
        settings?.github_mirror,
        settings?.update_proxy_url ?? ''
      );
      setCheckRes(res);
      if (!res.has_update) {
        setUpdateBanner({
          type: 'ok',
          text:
            res.component_changed === false
              ? `已是最新：${res.latest_version} 未包含 Master 端变更`
              : `当前已是最新版本 (${res.current_version})`,
        });
      }
    } catch (e: any) {
      setUpdateBanner({ type: 'err', text: `检查更新失败：${e?.message || '无法连接 GitHub'}` });
    } finally {
      setChecking(false);
    }
  };

  const handleSyncOnly = async () => {
    setSyncing(true);
    setUpdateBanner(null);
    try {
      const res = await api.syncDownloads({
        tag: checkRes?.latest_version || '',
        use_mirror: settings?.use_github_mirror,
        mirror_url: settings?.github_mirror,
        proxy_url: settings?.update_proxy_url ?? '',
      });
      setUpdateBanner({
        type: 'ok',
        text: `已同步 ${res.version} 全平台下载仓（成功 ${res.synced?.length || 0} 个文件${
          res.skipped?.length ? `，跳过 ${res.skipped.length} 个` : ''
        }），现在可直接在「节点」页一键更新各节点。`,
      });
      await load();
    } catch (e: any) {
      setUpdateBanner({ type: 'err', text: `同步下载仓失败：${e?.message || '未知错误'}` });
    } finally {
      setSyncing(false);
    }
  };

  // Poll /api/health until the restarted Master answers, then reload. A fixed delay races the
  // restart: if the new process is still booting (or migrating), the reload hits a 502.
  const waitForMasterRestart = async () => {
    const deadline = Date.now() + 60_000;
    while (Date.now() < deadline) {
      await new Promise((r) => setTimeout(r, 1200));
      try {
        const res = await fetch('/api/health', { cache: 'no-store' });
        if (res.ok) {
          window.location.reload();
          return;
        }
      } catch {
        // still down: connection refused or 502 from the reverse proxy
      }
    }
    setUpdateBanner({
      type: 'err',
      text: '等待 Master 重启超时，请稍后手动刷新页面，或检查 systemctl status mofrp-master。',
    });
    setUpdatingMaster(false);
  };

  const handleSelfUpdateMaster = async () => {
    const target = checkRes?.latest_version || '最新版本';
    if (
      !confirm(
        `将拉取 ${target} 全平台二进制至内置下载仓，并原子替换当前 Master 后重启（systemd 自动拉起约 3 秒）。确认继续？`
      )
    ) {
      return;
    }
    setUpdatingMaster(true);
    setUpdateBanner(null);
    try {
      const res = await api.selfUpdateMaster({
        tag: checkRes?.latest_version || '',
        use_mirror: settings?.use_github_mirror,
        mirror_url: settings?.github_mirror,
        proxy_url: settings?.update_proxy_url ?? '',
      });
      setUpdateBanner({
        type: 'ok',
        text: `Master 已更新至 ${res.version} 并同步 ${res.synced?.length || 0} 个全平台产物，正在等待服务就绪后自动刷新...`,
      });
      await waitForMasterRestart();
    } catch (e: any) {
      setUpdateBanner({ type: 'err', text: `更新 Master 失败：${e?.message || '未知错误'}` });
      setUpdatingMaster(false);
    }
  };

  const downloads: DownloadItem[] = verInfo?.downloads || [];
  const baseOrigin = (settings?.download_base_url || window.location.origin).replace(/\/+$/, '');

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-lg font-semibold tracking-tight">系统设置、版本更新与审计</h2>
        <p className="text-xs text-[var(--text-secondary)] mt-0.5">
          控制注册策略、默认配额、GitHub 在线更新与全平台内置下载仓
        </p>
      </div>

      {/* Card 1: Version Update & Built-in Download Repository */}
      <Card className="p-5 space-y-4">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div>
            <div className="flex items-center gap-2">
              <PackageCheck className="w-4 h-4 text-[var(--text-secondary)]" />
              <h3 className="text-sm font-medium">版本更新与内置下载仓</h3>
              <span className="px-2 py-0.5 rounded font-mono-num text-[11px] bg-[var(--bg-subtle)] text-[var(--text-primary)]">
                Master {verInfo?.version || '—'}
              </span>
              {verInfo?.synced_version && (
                <StatusBadge status="ok" label={`已缓存 ${verInfo.synced_version}`} />
              )}
            </div>
            <p className="text-xs text-[var(--text-secondary)] mt-1">
              更新 Master 时会同步拉取全平台二进制至内置 <span className="font-mono-num">/downloads/</span>，供节点一键 OTA 更新与团队下载 Windows 客户端。
            </p>
          </div>

          <div className="flex items-center gap-2 flex-wrap">
            <Button variant="secondary" size="sm" onClick={handleCheckUpdate} disabled={checking}>
              <RefreshCw className={`w-3.5 h-3.5 ${checking ? 'animate-spin' : ''}`} />
              {checking ? '检查中...' : '检查更新'}
            </Button>
            <Button variant="secondary" size="sm" onClick={handleSyncOnly} disabled={syncing || updatingMaster}>
              <Download className="w-3.5 h-3.5" />
              {syncing ? '同步中...' : '同步下载仓'}
            </Button>
            <Button size="sm" onClick={handleSelfUpdateMaster} disabled={updatingMaster || syncing}>
              <ArrowUpCircle className="w-3.5 h-3.5" />
              {updatingMaster
                ? '更新中...'
                : checkRes && !checkRes.has_update && checkRes.component_changed === false
                ? '重新部署 Master 并同步'
                : '更新 Master 并同步'}
            </Button>
          </div>
        </div>

        {settings && (
          <div className="space-y-3 pt-2 border-t border-[var(--border-subtle)]">
            <div className="grid grid-cols-1 md:grid-cols-2 gap-3 items-start">
              <div className="flex items-center justify-between p-2.5 rounded-lg bg-[var(--bg-subtle)]/60 border border-[var(--border-subtle)] md:mt-5">
                <div>
                  <div className="text-xs font-medium text-[var(--text-primary)]">GitHub 加速源</div>
                  <div className="text-[11px] text-[var(--text-muted)]">关闭则直连 GitHub（可配合下方代理使用）</div>
                </div>
                <Switch
                  checked={settings.use_github_mirror}
                  onChange={(v) => setSettings({ ...settings, use_github_mirror: v })}
                />
              </div>
              <Input
                label="加速源地址"
                value={settings.github_mirror}
                onChange={(e) => setSettings({ ...settings, github_mirror: e.target.value })}
                placeholder="https://ghfast.top/"
                className="font-mono-num"
              />
              <Input
                label="Master 更新代理地址（可选）"
                value={settings.update_proxy_url || ''}
                onChange={(e) => setSettings({ ...settings, update_proxy_url: e.target.value })}
                placeholder="http://127.0.0.1:7890 或 socks5://127.0.0.1:1080"
                hint="用于 Master 检查更新与拉取 Release，支持 http / https / socks5 / socks5h，留空则直连或遵循环境变量"
                className="font-mono-num"
              />
              <Input
                label="内置下载外网地址（可选）"
                value={settings.download_base_url}
                onChange={(e) => setSettings({ ...settings, download_base_url: e.target.value })}
                placeholder="留空自动使用当前访问域名"
                hint="用于生成节点一键安装脚本和内置下载仓链接"
                className="font-mono-num"
              />
            </div>
            <div className="flex justify-end">
              <Button
                type="button"
                variant="secondary"
                size="sm"
                onClick={handleSaveUpdateConfig}
                disabled={savingUpdateCfg}
              >
                {savingUpdateCfg ? '保存中...' : '保存更新配置'}
              </Button>
            </div>
          </div>
        )}

        {checkRes && (
          <div className="p-3.5 rounded-lg bg-[var(--bg-subtle)] border border-[var(--border-subtle)] space-y-1.5 text-xs">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-2 font-mono-num">
                <span>最新版本：{checkRes.latest_version}</span>
                {checkRes.has_update ? (
                  <StatusBadge status="warn" label="发现新版本" />
                ) : (
                  <StatusBadge status="ok" label="已是最新" />
                )}
              </div>
              <a
                href={checkRes.release_url}
                target="_blank"
                rel="noreferrer"
                className="inline-flex items-center gap-1 text-[11px] text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
              >
                Release 页面 <ExternalLink className="w-3 h-3" />
              </a>
            </div>
            {checkRes.release_notes && (
              <pre className="text-[11px] text-[var(--text-secondary)] whitespace-pre-wrap font-sans m-0 max-h-32 overflow-y-auto">
                {checkRes.release_notes}
              </pre>
            )}
          </div>
        )}

        {updateBanner && (
          <div
            className={`px-3.5 py-2.5 rounded-lg text-xs border ${
              updateBanner.type === 'ok'
                ? 'bg-[var(--status-ok-bg)] text-[var(--status-ok)] border-[var(--status-ok)]/20'
                : 'bg-[var(--status-err-bg)] text-[var(--status-err)] border-[var(--status-err)]/20'
            }`}
          >
            {updateBanner.text}
          </div>
        )}

        {downloads.length > 0 && (
          <div className="pt-2 border-t border-[var(--border-subtle)]">
            <div className="text-[11px] font-medium text-[var(--text-secondary)] mb-2">
              内置下载仓文件（共 {downloads.length} 项 · 团队成员可直接通过链接下载）
            </div>
            <div className="overflow-x-auto rounded-lg border border-[var(--border-subtle)]">
              <table className="w-full text-left border-collapse text-xs">
                <thead>
                  <tr className="border-b border-[var(--border-subtle)] text-[11px] text-[var(--text-secondary)] bg-[var(--bg-subtle)]/50">
                    <th className="py-2 px-3">文件名</th>
                    <th className="py-2 px-3">大小</th>
                    <th className="py-2 px-3">SHA-256</th>
                    <th className="py-2 px-3 text-right">操作</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-[var(--border-subtle)] font-mono-num">
                  {downloads.map((d) => {
                    const url = `${baseOrigin}/downloads/${d.name}`;
                    return (
                      <tr key={d.name}>
                        <td className="py-2 px-3 text-[var(--text-primary)]">{d.name}</td>
                        <td className="py-2 px-3 text-[var(--text-secondary)]">{formatBytes(d.size)}</td>
                        <td className="py-2 px-3 text-[var(--text-muted)]">
                          {d.sha256 ? d.sha256.slice(0, 12) + '…' : '—'}
                        </td>
                        <td className="py-2 px-3 text-right">
                          <div className="inline-flex items-center gap-1.5">
                            <CopyButton text={url} label="复制链接" />
                            <a
                              href={url}
                              className="inline-flex items-center px-2 py-1 rounded-md text-[11px] border border-[var(--border-subtle)] text-[var(--text-secondary)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-subtle)]"
                            >
                              下载
                            </a>
                          </div>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          </div>
        )}
      </Card>

      {/* Card 2: Platform Settings */}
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
              <span className={`text-xs ${savedErr ? 'text-[var(--status-err)]' : 'text-[var(--status-ok)]'}`}>
                {savedErr || savedMsg}
              </span>
              <Button type="submit">保存设置</Button>
            </div>
          </form>
        </Card>
      )}

      {/* Card 3: Audit Logs */}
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
