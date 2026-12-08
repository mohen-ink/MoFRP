import { useEffect, useState } from 'react';
import {
  ResponsiveContainer,
  AreaChart,
  Area,
  XAxis,
  YAxis,
  Tooltip,
  CartesianGrid,
} from 'recharts';
import { formatBytes, type DashboardData } from '@mofrp/shared';
import { useAuth } from '../context/AuthContext';
import { Card } from '../components/ui';

export function DashboardPage() {
  const { api, wsTick } = useAuth();
  const [data, setData] = useState<DashboardData | null>(null);

  useEffect(() => {
    api.dashboard().then(setData).catch(() => {});
  }, [api, wsTick]);

  const quotaPct =
    data && data.user_quota_bytes > 0
      ? Math.min(100, Math.round((data.user_used_bytes / data.user_quota_bytes) * 100))
      : 0;

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-lg font-semibold tracking-tight text-[var(--text-primary)]">概览</h2>
        <p className="text-xs text-[var(--text-secondary)] mt-0.5">
          实时节点、设备与隧道转发状态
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
          label="近 24 小时流量"
          value={data ? formatBytes(data.traffic_24h_in + data.traffic_24h_out) : '—'}
          sub={
            data
              ? `入 ${formatBytes(data.traffic_24h_in)} · 出 ${formatBytes(data.traffic_24h_out)}`
              : '统计中'
          }
        />
      </div>

      {/* Quota bar if user has quota */}
      {data && data.user_quota_bytes > 0 && (
        <Card className="p-5">
          <div className="flex items-center justify-between text-xs mb-2">
            <span className="font-medium text-[var(--text-primary)]">我的流量配额</span>
            <span className="font-mono-num text-[var(--text-secondary)]">
              {formatBytes(data.user_used_bytes)} / {formatBytes(data.user_quota_bytes)} ({quotaPct}%)
            </span>
          </div>
          <div className="h-2 rounded-full bg-[var(--bg-subtle)] overflow-hidden">
            <div
              className="h-full rounded-full transition-all duration-300"
              style={{
                width: `${quotaPct}%`,
                backgroundColor:
                  quotaPct >= 90
                    ? 'var(--status-err)'
                    : quotaPct >= 75
                    ? 'var(--status-warn)'
                    : 'var(--status-ok)',
              }}
            />
          </div>
        </Card>
      )}

      {/* 24h Traffic Chart (Monochrome + Pine Green, Zero Blue/Purple) */}
      <Card className="p-5">
        <div className="flex items-center justify-between mb-4">
          <div>
            <h3 className="text-sm font-medium text-[var(--text-primary)]">24 小时流量趋势</h3>
            <p className="text-[11px] text-[var(--text-muted)] mt-0.5">按小时聚合统计</p>
          </div>
          <div className="flex items-center gap-4 text-[11px] text-[var(--text-secondary)]">
            <span className="inline-flex items-center gap-1.5">
              <span className="w-2.5 h-0.5 rounded bg-[var(--chart-in)]" />
              入站流量
            </span>
            <span className="inline-flex items-center gap-1.5">
              <span className="w-2.5 h-0.5 rounded bg-[var(--chart-out)]" />
              出站流量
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
                interval={2}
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
