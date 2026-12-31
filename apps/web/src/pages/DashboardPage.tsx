import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  ResponsiveContainer,
  AreaChart,
  Area,
  XAxis,
  YAxis,
  Tooltip,
  CartesianGrid,
} from 'recharts';
import { Calendar, Gauge, HardDrive, Layers } from 'lucide-react';
import {
  formatBytes,
  type DashboardData,
  type DashboardQuery,
  type TrafficRangePreset,
} from '@mofrp/shared';
import { useAuth } from '../context/AuthContext';
import { Button, Card } from '../components/ui';

const RANGE_OPTIONS: { key: TrafficRangePreset; label: string; metricTitle: string }[] = [
  { key: '6h', label: '近 6 小时', metricTitle: '近 6 小时流量' },
  { key: '24h', label: '近 24 小时', metricTitle: '近 24 小时流量' },
  { key: 'today', label: '今日', metricTitle: '今日流量' },
  { key: '7d', label: '近 7 天', metricTitle: '近 7 天流量' },
  { key: '30d', label: '近 30 天', metricTitle: '近 30 天流量' },
  { key: 'this_month', label: '本月', metricTitle: '本月流量' },
  { key: '90d', label: '近 90 天', metricTitle: '近 90 天流量' },
  { key: 'custom', label: '自定义', metricTitle: '自定义时段流量' },
];

const GRANULARITY_LABEL: Record<'hour' | 'day' | 'month', string> = {
  hour: '按小时聚合',
  day: '按天聚合',
  month: '按月聚合',
};

function toLocalDateTimeInput(d: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function formatRangeTimestamp(ts: number, granularity: 'hour' | 'day' | 'month'): string {
  const d = new Date(ts * 1000);
  const pad = (n: number) => String(n).padStart(2, '0');
  const datePart = `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
  if (granularity === 'hour') {
    return `${datePart} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
  }
  return datePart;
}

const WS_REFRESH_INTERVAL_MS = 2500;

export function DashboardPage() {
  const { api, user, wsTick } = useAuth();
  const [data, setData] = useState<DashboardData | null>(null);
  const [rangePreset, setRangePreset] = useState<TrafficRangePreset>('24h');

  const defaultCustom = useMemo(() => {
    const end = new Date();
    end.setMinutes(0, 0, 0);
    const start = new Date(end.getTime() - 7 * 24 * 3600 * 1000);
    return {
      start: toLocalDateTimeInput(start),
      end: toLocalDateTimeInput(end),
    };
  }, []);

  const [customStart, setCustomStart] = useState(defaultCustom.start);
  const [customEnd, setCustomEnd] = useState(defaultCustom.end);
  const [appliedCustom, setAppliedCustom] = useState<{ start: string; end: string } | null>(null);
  const [rangeErr, setRangeErr] = useState('');

  const tzOffsetMinutes = useMemo(() => -new Date().getTimezoneOffset(), []);
  const requestSeqRef = useRef(0);
  const lastLoadAtRef = useRef(0);
  const wsThrottleTimerRef = useRef<number | null>(null);
  const prevWsTickRef = useRef(wsTick);

  const loadDashboard = useCallback(async () => {
    const query: DashboardQuery = {
      range: rangePreset,
      tz_offset: tzOffsetMinutes,
    };
    if (rangePreset === 'custom') {
      if (!appliedCustom) return;
      query.start = appliedCustom.start;
      query.end = appliedCustom.end;
    }
    const seq = ++requestSeqRef.current;
    lastLoadAtRef.current = Date.now();
    try {
      const res = await api.dashboard(query);
      if (seq !== requestSeqRef.current) return;
      setData(res);
      setRangeErr('');
    } catch (e: any) {
      if (seq !== requestSeqRef.current) return;
      setRangeErr(e?.message || '流量统计加载失败');
    }
  }, [api, rangePreset, appliedCustom, tzOffsetMinutes]);

  const loadDashboardRef = useRef(loadDashboard);
  loadDashboardRef.current = loadDashboard;

  // Initial load & immediate reload when user changes time range
  useEffect(() => {
    if (wsThrottleTimerRef.current !== null) {
      window.clearTimeout(wsThrottleTimerRef.current);
      wsThrottleTimerRef.current = null;
    }
    loadDashboard();
  }, [loadDashboard]);

  // Throttled silent refresh on WebSocket notifications
  useEffect(() => {
    if (wsTick === prevWsTickRef.current) return;
    prevWsTickRef.current = wsTick;
    if (document.hidden) return;

    const elapsed = Date.now() - lastLoadAtRef.current;
    if (elapsed >= WS_REFRESH_INTERVAL_MS) {
      if (wsThrottleTimerRef.current !== null) {
        window.clearTimeout(wsThrottleTimerRef.current);
        wsThrottleTimerRef.current = null;
      }
      loadDashboardRef.current();
      return;
    }
    if (wsThrottleTimerRef.current === null) {
      wsThrottleTimerRef.current = window.setTimeout(() => {
        wsThrottleTimerRef.current = null;
        if (!document.hidden) {
          loadDashboardRef.current();
        }
      }, WS_REFRESH_INTERVAL_MS - elapsed);
    }
  }, [wsTick]);

  // Refresh when tab returns to foreground; clean up timers and invalidate in-flight requests on unmount
  useEffect(() => {
    const onVisibilityChange = () => {
      if (!document.hidden && Date.now() - lastLoadAtRef.current >= WS_REFRESH_INTERVAL_MS) {
        loadDashboardRef.current();
      }
    };
    document.addEventListener('visibilitychange', onVisibilityChange);
    return () => {
      document.removeEventListener('visibilitychange', onVisibilityChange);
      if (wsThrottleTimerRef.current !== null) {
        window.clearTimeout(wsThrottleTimerRef.current);
        wsThrottleTimerRef.current = null;
      }
      requestSeqRef.current += 1;
    };
  }, []);

  const handleSelectPreset = (key: TrafficRangePreset) => {
    setRangeErr('');
    if (key === 'custom') {
      setRangePreset('custom');
      if (!appliedCustom) {
        const s = new Date(customStart);
        const e = new Date(customEnd);
        if (!Number.isNaN(s.getTime()) && !Number.isNaN(e.getTime()) && e > s) {
          setAppliedCustom({ start: s.toISOString(), end: e.toISOString() });
        }
      }
      return;
    }
    setRangePreset(key);
  };

  const handleApplyCustom = (e: React.FormEvent) => {
    e.preventDefault();
    setRangeErr('');
    const s = new Date(customStart);
    const endDate = new Date(customEnd);
    if (Number.isNaN(s.getTime()) || Number.isNaN(endDate.getTime())) {
      setRangeErr('请选择有效的开始和结束时间');
      return;
    }
    if (endDate <= s) {
      setRangeErr('结束时间必须晚于开始时间');
      return;
    }
    if (endDate.getTime() - s.getTime() > 366 * 24 * 3600 * 1000) {
      setRangeErr('自定义时间跨度最长支持 366 天');
      return;
    }
    setRangePreset('custom');
    setAppliedCustom({ start: s.toISOString(), end: endDate.toISOString() });
  };

  const quota = useMemo(() => {
    if (data?.user_quota) return data.user_quota;
    if (user) {
      return {
        max_tunnels: user.max_tunnels,
        used_tunnels: data?.tunnels.total ?? 0,
        max_bandwidth_mbps: user.max_bandwidth_mbps,
        traffic_quota_bytes: data?.user_quota_bytes ?? user.traffic_quota_bytes,
        traffic_used_bytes: data?.user_used_bytes ?? user.traffic_used_bytes,
      };
    }
    return null;
  }, [data, user]);

  const trafficQuotaPct =
    quota && quota.traffic_quota_bytes > 0
      ? Math.min(100, Math.round((quota.traffic_used_bytes / quota.traffic_quota_bytes) * 100))
      : 0;
  const trafficExhausted =
    Boolean(quota && quota.traffic_quota_bytes > 0 && quota.traffic_used_bytes >= quota.traffic_quota_bytes);

  const tunnelQuotaPct =
    quota && quota.max_tunnels > 0
      ? Math.min(100, Math.round((quota.used_tunnels / quota.max_tunnels) * 100))
      : 0;
  const tunnelFull = Boolean(quota && quota.max_tunnels > 0 && quota.used_tunnels >= quota.max_tunnels);

  const rangeIn = data?.traffic_range_in ?? data?.traffic_24h_in ?? 0;
  const rangeOut = data?.traffic_range_out ?? data?.traffic_24h_out ?? 0;
  const activeOption = RANGE_OPTIONS.find((o) => o.key === rangePreset) || RANGE_OPTIONS[1];
  const granularity = data?.traffic_range?.granularity || 'hour';

  const rangeWindowText = data?.traffic_range
    ? `${formatRangeTimestamp(data.traffic_range.start_ts, granularity)} ~ ${formatRangeTimestamp(
        data.traffic_range.end_ts,
        granularity
      )}`
    : '';

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-lg font-semibold tracking-tight text-[var(--text-primary)]">概览</h2>
        <p className="text-xs text-[var(--text-secondary)] mt-0.5">
          实时节点、设备、个人配额与隧道流量统计
        </p>
      </div>

      {/* KPI Metrics */}
      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
        <MetricCard
          label="在线节点"
          value={data ? `${data.nodes.online} / ${data.nodes.total}` : '—'}
          sub="中心化内存 frp/server"
        />
        <MetricCard
          label="在线客户端"
          value={data ? `${data.clients.online} / ${data.clients.total}` : '—'}
          sub="心跳互锁受控设备"
        />
        <MetricCard
          label="运行中隧道"
          value={data ? `${data.tunnels.running} / ${data.tunnels.total}` : '—'}
          sub="TCP / UDP / HTTP / HTTPS"
        />
        <MetricCard
          label={activeOption.metricTitle}
          value={data ? formatBytes(rangeIn + rangeOut) : '—'}
          sub={
            data
              ? `入 ${formatBytes(rangeIn)} · 出 ${formatBytes(rangeOut)}`
              : '统计中'
          }
        />
      </div>

      {/* Personal Quota Card (always visible for every user) */}
      {quota && (
        <Card className="p-5">
          <div className="flex items-center justify-between gap-2 mb-4">
            <div>
              <h3 className="text-sm font-medium text-[var(--text-primary)]">我的配额使用情况</h3>
              <p className="text-[11px] text-[var(--text-muted)] mt-0.5">
                当前账号（{user?.username || '—'}）的流量、隧道数量与带宽上限
              </p>
            </div>
            {trafficExhausted && (
              <span className="inline-flex items-center px-2 py-0.5 rounded-full text-[11px] font-medium bg-[var(--status-err-bg)] text-[var(--status-err)]">
                流量配额已耗尽
              </span>
            )}
          </div>

          <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
            {/* Traffic Quota */}
            <div className="rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-canvas)]/60 p-3.5 space-y-2">
              <div className="flex items-center justify-between text-xs">
                <span className="inline-flex items-center gap-1.5 text-[var(--text-secondary)]">
                  <HardDrive className="w-3.5 h-3.5" />
                  流量配额
                </span>
                {quota.traffic_quota_bytes > 0 ? (
                  <span
                    className={`font-mono-num text-[11px] font-medium ${
                      trafficQuotaPct >= 90
                        ? 'text-[var(--status-err)]'
                        : trafficQuotaPct >= 75
                        ? 'text-[var(--status-warn)]'
                        : 'text-[var(--text-secondary)]'
                    }`}
                  >
                    {trafficQuotaPct}%
                  </span>
                ) : (
                  <span className="text-[10.5px] px-1.5 py-0.5 rounded bg-[var(--bg-subtle)] text-[var(--text-secondary)]">
                    不限
                  </span>
                )}
              </div>
              <div className="font-mono-num text-sm font-semibold text-[var(--text-primary)]">
                {formatBytes(quota.traffic_used_bytes)}
                <span className="text-xs font-normal text-[var(--text-muted)]">
                  {' / '}
                  {quota.traffic_quota_bytes > 0 ? formatBytes(quota.traffic_quota_bytes) : '不限'}
                </span>
              </div>
              {quota.traffic_quota_bytes > 0 ? (
                <>
                  <div className="h-1.5 rounded-full bg-[var(--bg-subtle)] overflow-hidden">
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
                  <p className="text-[11px] text-[var(--text-muted)] font-mono-num">
                    剩余{' '}
                    {formatBytes(Math.max(0, quota.traffic_quota_bytes - quota.traffic_used_bytes))}
                  </p>
                </>
              ) : (
                <p className="text-[11px] text-[var(--text-muted)]">
                  当前账号未设置总流量上限
                </p>
              )}
            </div>

            {/* Tunnel Count Quota */}
            <div className="rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-canvas)]/60 p-3.5 space-y-2">
              <div className="flex items-center justify-between text-xs">
                <span className="inline-flex items-center gap-1.5 text-[var(--text-secondary)]">
                  <Layers className="w-3.5 h-3.5" />
                  隧道数量
                </span>
                {quota.max_tunnels > 0 ? (
                  <span
                    className={`font-mono-num text-[11px] font-medium ${
                      tunnelFull
                        ? 'text-[var(--status-err)]'
                        : tunnelQuotaPct >= 80
                        ? 'text-[var(--status-warn)]'
                        : 'text-[var(--text-secondary)]'
                    }`}
                  >
                    {tunnelQuotaPct}%
                  </span>
                ) : (
                  <span className="text-[10.5px] px-1.5 py-0.5 rounded bg-[var(--bg-subtle)] text-[var(--text-secondary)]">
                    不限
                  </span>
                )}
              </div>
              <div className="font-mono-num text-sm font-semibold text-[var(--text-primary)]">
                {quota.used_tunnels}
                <span className="text-xs font-normal text-[var(--text-muted)]">
                  {' / '}
                  {quota.max_tunnels > 0 ? `${quota.max_tunnels} 条` : '不限'}
                </span>
              </div>
              {quota.max_tunnels > 0 ? (
                <>
                  <div className="h-1.5 rounded-full bg-[var(--bg-subtle)] overflow-hidden">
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
                  <p className="text-[11px] text-[var(--text-muted)] font-mono-num">
                    {tunnelFull
                      ? '已达隧道创建上限'
                      : `还可新建 ${Math.max(0, quota.max_tunnels - quota.used_tunnels)} 条`}
                  </p>
                </>
              ) : (
                <p className="text-[11px] text-[var(--text-muted)]">
                  当前账号未限制隧道创建数量
                </p>
              )}
            </div>

            {/* Bandwidth Limit */}
            <div className="rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-canvas)]/60 p-3.5 space-y-2">
              <div className="flex items-center justify-between text-xs">
                <span className="inline-flex items-center gap-1.5 text-[var(--text-secondary)]">
                  <Gauge className="w-3.5 h-3.5" />
                  带宽上限
                </span>
                {quota.max_bandwidth_mbps <= 0 && (
                  <span className="text-[10.5px] px-1.5 py-0.5 rounded bg-[var(--bg-subtle)] text-[var(--text-secondary)]">
                    不限
                  </span>
                )}
              </div>
              <div className="font-mono-num text-sm font-semibold text-[var(--text-primary)]">
                {quota.max_bandwidth_mbps > 0 ? `${quota.max_bandwidth_mbps} Mbps` : '不限速'}
              </div>
              <p className="text-[11px] text-[var(--text-muted)] leading-relaxed">
                {quota.max_bandwidth_mbps > 0
                  ? '单条隧道生效带宽不超过此账号上限'
                  : '当前账号未设置单隧道速率限制'}
              </p>
            </div>
          </div>
        </Card>
      )}

      {/* Traffic Trend Chart with Multi-range & Custom Range Picker */}
      <Card className="p-5">
        <div className="flex flex-col gap-3 mb-4">
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div>
              <h3 className="text-sm font-medium text-[var(--text-primary)]">流量趋势统计</h3>
              <p className="text-[11px] text-[var(--text-muted)] mt-0.5 font-mono-num">
                {GRANULARITY_LABEL[granularity]}
                {rangeWindowText ? ` · ${rangeWindowText}` : ''}
                {data ? ` · 合计 ${formatBytes(rangeIn + rangeOut)}` : ''}
              </p>
            </div>

            <div className="flex flex-wrap items-center gap-1 p-1 rounded-lg bg-[var(--bg-subtle)] border border-[var(--border-subtle)]">
              {RANGE_OPTIONS.map((opt) => (
                <button
                  key={opt.key}
                  type="button"
                  onClick={() => handleSelectPreset(opt.key)}
                  className={`px-2.5 py-1 rounded-md text-[11px] font-medium transition-colors cursor-pointer ${
                    rangePreset === opt.key
                      ? 'bg-[var(--bg-surface)] text-[var(--text-primary)] shadow-xs border border-[var(--border-subtle)]'
                      : 'text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
                  }`}
                >
                  {opt.label}
                </button>
              ))}
            </div>
          </div>

          {rangePreset === 'custom' && (
            <form
              onSubmit={handleApplyCustom}
              className="flex flex-wrap items-end gap-2.5 p-3 rounded-lg bg-[var(--bg-canvas)] border border-[var(--border-subtle)]"
            >
              <div className="flex items-center gap-1.5 text-xs text-[var(--text-secondary)] self-center mr-1">
                <Calendar className="w-3.5 h-3.5" />
                <span>自定义范围</span>
              </div>
              <label className="space-y-1">
                <span className="block text-[10.5px] text-[var(--text-muted)]">开始时间</span>
                <input
                  type="datetime-local"
                  value={customStart}
                  onChange={(e) => setCustomStart(e.target.value)}
                  className="h-8 px-2.5 rounded-lg text-xs font-mono-num bg-[var(--bg-surface)] text-[var(--text-primary)] border border-[var(--border-subtle)] focus:outline-none focus:border-[var(--text-primary)]"
                  required
                />
              </label>
              <label className="space-y-1">
                <span className="block text-[10.5px] text-[var(--text-muted)]">结束时间</span>
                <input
                  type="datetime-local"
                  value={customEnd}
                  onChange={(e) => setCustomEnd(e.target.value)}
                  className="h-8 px-2.5 rounded-lg text-xs font-mono-num bg-[var(--bg-surface)] text-[var(--text-primary)] border border-[var(--border-subtle)] focus:outline-none focus:border-[var(--text-primary)]"
                  required
                />
              </label>
              <Button type="submit" size="sm">
                应用
              </Button>
            </form>
          )}

          {rangeErr && (
            <div className="px-3 py-2 rounded-lg text-xs bg-[var(--status-err-bg)] text-[var(--status-err)]">
              {rangeErr}
            </div>
          )}

          <div className="flex items-center justify-end gap-4 text-[11px] text-[var(--text-secondary)]">
            <span className="inline-flex items-center gap-1.5">
              <span className="w-2.5 h-0.5 rounded bg-[var(--chart-in)]" />
              入站流量（{formatBytes(rangeIn)}）
            </span>
            <span className="inline-flex items-center gap-1.5">
              <span className="w-2.5 h-0.5 rounded bg-[var(--chart-out)]" />
              出站流量（{formatBytes(rangeOut)}）
            </span>
          </div>
        </div>

        <div className="h-64 w-full">
          <ResponsiveContainer width="100%" height="100%">
            <AreaChart data={data?.traffic_series || []} margin={{ top: 8, right: 8, left: 0, bottom: 0 }}>
              <CartesianGrid strokeDasharray="3 3" stroke="var(--border-subtle)" vertical={false} />
              <XAxis
                dataKey="hour"
                tick={{ fontSize: 11, fill: 'var(--text-muted)' }}
                axisLine={false}
                tickLine={false}
                minTickGap={28}
              />
              <YAxis
                tick={{ fontSize: 11, fill: 'var(--text-muted)' }}
                axisLine={false}
                tickLine={false}
                width={58}
                tickFormatter={(v) => formatBytes(Number(v))}
              />
              <Tooltip
                contentStyle={{
                  backgroundColor: 'var(--bg-surface)',
                  border: '1px solid var(--border-subtle)',
                  borderRadius: 8,
                  fontSize: 12,
                  color: 'var(--text-primary)',
                }}
                formatter={(value: any, name: any) => [
                  formatBytes(Number(value)),
                  name === 'bytes_in' ? '入站' : '出站',
                ]}
              />
              <Area
                type="monotone"
                dataKey="bytes_in"
                stroke="var(--chart-in)"
                strokeWidth={1.75}
                fill="var(--chart-in)"
                fillOpacity={0.08}
              />
              <Area
                type="monotone"
                dataKey="bytes_out"
                stroke="var(--chart-out)"
                strokeWidth={1.5}
                fill="var(--chart-out)"
                fillOpacity={0.06}
              />
            </AreaChart>
          </ResponsiveContainer>
        </div>
      </Card>
    </div>
  );
}

function MetricCard({ label, value, sub }: { label: string; value: string; sub: string }) {
  return (
    <Card className="p-4">
      <p className="text-xs text-[var(--text-secondary)]">{label}</p>
      <p className="font-mono-num text-2xl font-semibold tracking-tight text-[var(--text-primary)] mt-1.5">
        {value}
      </p>
      <p className="text-[11px] text-[var(--text-muted)] mt-1">{sub}</p>
    </Card>
  );
}
