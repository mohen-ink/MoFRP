import type { Node, Tunnel } from './types';

export function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let idx = 0;
  let val = bytes;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx++;
  }
  return `${val < 10 && idx > 0 ? val.toFixed(2) : val < 100 && idx > 0 ? val.toFixed(1) : Math.round(val)} ${units[idx]}`;
}

export function formatTime(iso?: string): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '—';
  return d.toLocaleString('zh-CN', {
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false,
  });
}

export function formatTunnelEndpoint(tunnel: Tunnel, nodeOverride?: Node): string {
  const node = nodeOverride || tunnel.node;
  if (!node) return tunnel.remote_port ? `:${tunnel.remote_port}` : tunnel.subdomain;

  if (tunnel.protocol === 'tcp' || tunnel.protocol === 'udp') {
    return `${node.host}:${tunnel.remote_port}`;
  }
  const host = node.subdomain_host ? `${tunnel.subdomain}.${node.subdomain_host}` : tunnel.subdomain;
  if (tunnel.protocol === 'http') {
    if (node.vhost_http_port > 0) {
      const portSuffix = node.vhost_http_port !== 80 ? `:${node.vhost_http_port}` : '';
      return `http://${host}${portSuffix}`;
    }
    if (node.auto_https && node.vhost_https_port > 0) {
      const httpsSuffix = node.vhost_https_port !== 443 ? `:${node.vhost_https_port}` : '';
      return `https://${host}${httpsSuffix}`;
    }
    return `http://${host}`;
  }
  const portSuffix = node.vhost_https_port && node.vhost_https_port !== 443 ? `:${node.vhost_https_port}` : '';
  return `https://${host}${portSuffix}`;
}
