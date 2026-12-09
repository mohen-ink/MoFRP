import React, { useCallback, useEffect, useState } from 'react';
import { ShieldCheck, Plus, RefreshCw, Trash2, Upload, KeyRound, Sparkles } from 'lucide-react';
import { formatTime, type Certificate, type DNSProvider, type Node } from '@mofrp/shared';
import { useAuth } from '../context/AuthContext';
import {
  Button,
  Card,
  EmptyState,
  Input,
  Modal,
  Select,
  StatusBadge,
  Switch,
} from '../components/ui';

export function CertificatesPage() {
  const { api } = useAuth();
  const [providers, setProviders] = useState<DNSProvider[]>([]);
  const [certs, setCerts] = useState<Certificate[]>([]);
  const [nodes, setNodes] = useState<Node[]>([]);
  const [loading, setLoading] = useState(false);

  // Add DNS Provider modal
  const [provOpen, setProvOpen] = useState(false);
  const [provForm, setProvForm] = useState({
    name: 'Cloudflare 主账号',
    email: '',
    api_token: '',
    use_staging: false,
  });
  const [provErr, setProvErr] = useState('');
  const [provSaving, setProvSaving] = useState(false);

  // Issue ACME Cert modal
  const [issueNode, setIssueNode] = useState<Node | null>(null);
  const [selectedProvId, setSelectedProvId] = useState<number>(0);
  const [issuingId, setIssuingId] = useState<number | null>(null);
  const [opMsg, setOpMsg] = useState<{ type: 'ok' | 'err'; text: string } | null>(null);

  // Manual PEM upload modal
  const [manualNode, setManualNode] = useState<Node | null>(null);
  const [certPEM, setCertPEM] = useState('');
  const [keyPEM, setKeyPEM] = useState('');
  const [manualErr, setManualErr] = useState('');
  const [manualSaving, setManualSaving] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [pRes, cRes, nRes] = await Promise.all([
        api.listDNSProviders(),
        api.listCertificates(),
        api.listNodes(),
      ]);
      setProviders(pRes.providers || []);
      setCerts(cRes.certificates || []);
      setNodes(nRes.nodes || []);
      if ((pRes.providers || []).length > 0 && selectedProvId === 0) {
        setSelectedProvId(pRes.providers[0].id);
      }
    } finally {
      setLoading(false);
    }
  }, [api, selectedProvId]);

  useEffect(() => {
    load().catch(() => {});
  }, [load]);

  const handleCreateProvider = async (e: React.FormEvent) => {
    e.preventDefault();
    setProvErr('');
    setProvSaving(true);
    try {
      await api.createDNSProvider({
        name: provForm.name,
        provider: 'cloudflare',
        email: provForm.email,
        api_token: provForm.api_token,
        use_staging: provForm.use_staging,
      });
      setProvOpen(false);
      setProvForm({ name: 'Cloudflare 主账号', email: '', api_token: '', use_staging: false });
      await load();
    } catch (e: any) {
      setProvErr(e?.message || '保存失败');
    } finally {
      setProvSaving(false);
    }
  };

  const handleDeleteProvider = async (p: DNSProvider) => {
    if (!confirm(`确定删除 DNS 凭证「${p.name}」吗？`)) return;
    try {
      await api.deleteDNSProvider(p.id);
      await load();
    } catch (e: any) {
      alert(e?.message || '删除失败');
    }
  };

  const handleIssueCert = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!issueNode || !selectedProvId) return;
    setIssuingId(issueNode.id);
    setOpMsg(null);
    const targetNode = issueNode;
    setIssueNode(null);
    try {
      const res = await api.issueCertificate(targetNode.id, selectedProvId);
      setOpMsg({
        type: 'ok',
        text: `已成功为 ${targetNode.name} (${res.certificate.domain}) 签发并内存下发证书`,
      });
      await load();
    } catch (e: any) {
      setOpMsg({
        type: 'err',
        text: `${targetNode.name} 签发失败：${e?.message || '未知错误'}`,
      });
      await load();
    } finally {
      setIssuingId(null);
    }
  };

  const handleRenew = async (cert: Certificate) => {
    setIssuingId(cert.node_id);
    setOpMsg(null);
    try {
      await api.renewCertificate(cert.id);
      setOpMsg({ type: 'ok', text: `证书 ${cert.domain} 续签并热更新成功` });
      await load();
    } catch (e: any) {
      setOpMsg({ type: 'err', text: `续签失败：${e?.message || '未知错误'}` });
      await load();
    } finally {
      setIssuingId(null);
    }
  };

  const handleDeleteCert = async (cert: Certificate) => {
    if (!confirm(`确定删除 ${cert.domain} 的证书并关闭该节点的自动 HTTPS 终结吗？`)) return;
    await api.deleteCertificate(cert.id);
    await load();
  };

  const handleUploadManual = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!manualNode) return;
    setManualErr('');
    setManualSaving(true);
    try {
      await api.uploadManualCertificate(manualNode.id, certPEM, keyPEM);
      setManualNode(null);
      setCertPEM('');
      setKeyPEM('');
      setOpMsg({ type: 'ok', text: `已为 ${manualNode.name} 导入并热下发自定义证书` });
      await load();
    } catch (e: any) {
      setManualErr(e?.message || '导入失败');
    } finally {
      setManualSaving(false);
    }
  };

  const certByNode = new Map<number, Certificate>();
  certs.forEach((c) => certByNode.set(c.node_id, c));

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between gap-3">
        <div>
          <h2 className="text-lg font-semibold tracking-tight">证书管理与自动 HTTPS</h2>
          <p className="text-xs text-[var(--text-secondary)] mt-0.5">
            通过 Cloudflare DNS-01 自动为节点签发 Let&apos;s Encrypt 泛域名证书并提前 30 天续签；证书纯内存下发至节点终结 TLS，免装 Nginx / Caddy
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Button variant="secondary" onClick={load} disabled={loading}>
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            刷新
          </Button>
          <Button onClick={() => setProvOpen(true)}>
            <Plus className="w-3.5 h-3.5" />
            添加 Cloudflare 凭证
          </Button>
        </div>
      </div>

      {opMsg && (
        <div
          className={`px-4 py-2.5 rounded-xl text-xs border ${
            opMsg.type === 'ok'
              ? 'bg-[var(--status-ok-bg)] text-[var(--status-ok)] border-[var(--status-ok)]/20'
              : 'bg-[var(--status-err-bg)] text-[var(--status-err)] border-[var(--status-err)]/20'
          }`}
        >
          {opMsg.text}
        </div>
      )}

      {/* Section 1: DNS Providers */}
      <Card className="overflow-hidden">
        <div className="px-5 py-3.5 border-b border-[var(--border-subtle)] flex items-center justify-between">
          <div className="flex items-center gap-2">
            <KeyRound className="w-4 h-4 text-[var(--text-secondary)]" />
            <h3 className="text-sm font-medium">DNS API 凭证（AES-256-GCM 加密存储）</h3>
          </div>
          <span className="text-[11px] text-[var(--text-muted)]">仅需 Zone:DNS:Edit 权限的 API Token</span>
        </div>

        {providers.length === 0 ? (
          <EmptyState
            title="尚未配置 Cloudflare DNS API Token"
            desc="点击右上角「添加 Cloudflare 凭证」后，即可为下方节点一键签发 *.node.domain 泛域名证书"
          />
        ) : (
          <div className="divide-y divide-[var(--border-subtle)]">
            {providers.map((p) => (
              <div key={p.id} className="px-5 py-3 flex items-center justify-between gap-4 text-xs">
                <div className="flex items-center gap-3 min-w-0">
                  <span className="font-medium text-[var(--text-primary)]">{p.name}</span>
                  <StatusBadge status="muted" label="Cloudflare" />
                  {p.use_staging && <StatusBadge status="warn" label="Staging 测试环境" />}
                  <span className="font-mono-num text-[var(--text-muted)]">{p.email}</span>
                  <span className="font-mono-num text-[var(--text-muted)]">Token: {p.token_preview}</span>
                </div>
                <Button variant="ghost" size="icon" onClick={() => handleDeleteProvider(p)} title="删除凭证">
                  <Trash2 className="w-3.5 h-3.5 text-[var(--status-err)]" />
                </Button>
              </div>
            ))}
          </div>
        )}
      </Card>

      {/* Section 2: Node Wildcard Certificates */}
      <Card className="overflow-hidden">
        <div className="px-5 py-3.5 border-b border-[var(--border-subtle)] flex items-center justify-between">
          <div className="flex items-center gap-2">
            <ShieldCheck className="w-4 h-4 text-[var(--text-secondary)]" />
            <h3 className="text-sm font-medium">节点泛域名证书</h3>
          </div>
          <span className="text-[11px] text-[var(--text-muted)]">
            签发后自动启用节点 Auto-HTTPS，HTTP 隧道将直接提供 https:// 访问
          </span>
        </div>

        {nodes.length === 0 ? (
          <EmptyState title="暂无节点" desc="请先在「节点」页新增节点并填写泛解析根域名" />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse text-xs">
              <thead>
                <tr className="border-b border-[var(--border-subtle)] text-[11px] font-medium text-[var(--text-secondary)] bg-[var(--bg-subtle)]/50">
                  <th className="py-2.5 px-4">节点</th>
                  <th className="py-2.5 px-4">泛域名</th>
                  <th className="py-2.5 px-4">证书状态</th>
                  <th className="py-2.5 px-4">到期时间</th>
                  <th className="py-2.5 px-4 text-right">操作</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[var(--border-subtle)]">
                {nodes.map((n) => {
                  const cert = certByNode.get(n.id);
                  const isBusy = issuingId === n.id || cert?.status === 'issuing';
                  return (
                    <tr key={n.id}>
                      <td className="py-3 px-4">
                        <div className="font-medium text-[var(--text-primary)]">{n.name}</div>
                        <div className="text-[11px] font-mono-num text-[var(--text-muted)]">
                          HTTPS :{n.vhost_https_port || 443}
                        </div>
                      </td>
                      <td className="py-3 px-4 font-mono-num">
                        {n.subdomain_host ? (
                          <span className="text-[var(--text-primary)]">*.{n.subdomain_host}</span>
                        ) : (
                          <span className="text-[var(--text-muted)]">未配置泛域名（请先编辑节点）</span>
                        )}
                      </td>
                      <td className="py-3 px-4">
                        {isBusy ? (
                          <StatusBadge status="warn" label="ACME 签发中..." />
                        ) : !cert ? (
                          <StatusBadge status="muted" label="未签发" />
                        ) : cert.status === 'valid' ? (
                          <div className="flex items-center gap-1.5">
                            <StatusBadge
                              status="ok"
                              label={cert.source === 'acme' ? '有效 · 自动续签' : '有效 · 手动导入'}
                            />
                          </div>
                        ) : cert.status === 'expired' ? (
                          <StatusBadge status="err" label="已过期" />
                        ) : (
                          <div>
                            <StatusBadge status="err" label="签发异常" />
                            {cert.last_error && (
                              <div className="text-[11px] text-[var(--status-err)] mt-1 max-w-xs truncate" title={cert.last_error}>
                                {cert.last_error}
                              </div>
                            )}
                          </div>
                        )}
                      </td>
                      <td className="py-3 px-4 font-mono-num text-[var(--text-secondary)]">
                        {cert?.not_after ? formatTime(cert.not_after) : '—'}
                      </td>
                      <td className="py-3 px-4 text-right">
                        <div className="inline-flex items-center gap-1.5">
                          <Button
                            size="sm"
                            disabled={!n.subdomain_host || providers.length === 0 || isBusy}
                            onClick={() => {
                              setSelectedProvId(providers[0]?.id || 0);
                              setIssueNode(n);
                            }}
                          >
                            <Sparkles className="w-3.5 h-3.5" />
                            {cert ? '重新签发' : '一键签发'}
                          </Button>
                          {cert && cert.source === 'acme' && (
                            <Button
                              size="sm"
                              variant="secondary"
                              disabled={isBusy}
                              onClick={() => handleRenew(cert)}
                            >
                              续签
                            </Button>
                          )}
                          <Button
                            size="sm"
                            variant="secondary"
                            disabled={isBusy}
                            onClick={() => {
                              setManualErr('');
                              setCertPEM('');
                              setKeyPEM('');
                              setManualNode(n);
                            }}
                            title="手动上传 PEM 证书"
                          >
                            <Upload className="w-3.5 h-3.5" />
                          </Button>
                          {cert && (
                            <Button
                              size="icon"
                              variant="ghost"
                              disabled={isBusy}
                              onClick={() => handleDeleteCert(cert)}
                              title="删除证书"
                            >
                              <Trash2 className="w-3.5 h-3.5 text-[var(--status-err)]" />
                            </Button>
                          )}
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

      {/* Add Cloudflare Provider Modal */}
      <Modal open={provOpen} title="添加 Cloudflare DNS API 凭证" onClose={() => setProvOpen(false)}>
        <form onSubmit={handleCreateProvider} className="space-y-4">
          <Input
            label="凭证名称"
            value={provForm.name}
            onChange={(e) => setProvForm({ ...provForm, name: e.target.value })}
            required
          />
          <Input
            label="ACME 通知邮箱"
            type="email"
            placeholder="admin@yourdomain.com"
            value={provForm.email}
            onChange={(e) => setProvForm({ ...provForm, email: e.target.value })}
            required
          />
          <Input
            label="Cloudflare API Token"
            type="password"
            placeholder="需包含 Zone → DNS → Edit 权限"
            value={provForm.api_token}
            onChange={(e) => setProvForm({ ...provForm, api_token: e.target.value })}
            className="font-mono-num"
            required
          />
          <div className="flex items-center justify-between py-1">
            <div>
              <div className="text-xs font-medium text-[var(--text-primary)]">Let&apos;s Encrypt Staging 测试模式</div>
              <div className="text-[11px] text-[var(--text-muted)]">生产环境请保持关闭；仅排查 DNS 连通性时开启</div>
            </div>
            <Switch
              checked={provForm.use_staging}
              onChange={(v) => setProvForm({ ...provForm, use_staging: v })}
            />
          </div>
          {provErr && (
            <div className="px-3 py-2 rounded-lg text-xs bg-[var(--status-err-bg)] text-[var(--status-err)]">
              {provErr}
            </div>
          )}
          <div className="flex justify-end gap-2">
            <Button type="button" variant="secondary" onClick={() => setProvOpen(false)}>
              取消
            </Button>
            <Button type="submit" disabled={provSaving}>
              {provSaving ? '保存中...' : '加密保存'}
            </Button>
          </div>
        </form>
      </Modal>

      {/* Issue Certificate Confirmation Modal */}
      <Modal
        open={!!issueNode}
        title={issueNode ? `签发泛域名证书 · *.${issueNode.subdomain_host}` : ''}
        onClose={() => setIssueNode(null)}
      >
        {issueNode && (
          <form onSubmit={handleIssueCert} className="space-y-4">
            <p className="text-xs text-[var(--text-secondary)] leading-relaxed">
              将通过 Cloudflare DNS-01 向 Let&apos;s Encrypt 申请{' '}
              <span className="font-mono-num text-[var(--text-primary)]">*.{issueNode.subdomain_host}</span>{' '}
              与{' '}
              <span className="font-mono-num text-[var(--text-primary)]">{issueNode.subdomain_host}</span>{' '}
              双域名证书（耗时约 15–45 秒）。成功后将自动开启该节点的纯内存 HTTPS 终结。
            </p>
            <Select
              label="选择 DNS 凭证"
              value={selectedProvId}
              onChange={(e) => setSelectedProvId(Number(e.target.value))}
            >
              {providers.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name} ({p.email}){p.use_staging ? ' [Staging]' : ''}
                </option>
              ))}
            </Select>
            <div className="flex justify-end gap-2">
              <Button type="button" variant="secondary" onClick={() => setIssueNode(null)}>
                取消
              </Button>
              <Button type="submit">开始签发</Button>
            </div>
          </form>
        )}
      </Modal>

      {/* Manual PEM Upload Modal */}
      <Modal
        open={!!manualNode}
        title={manualNode ? `手动导入证书 · ${manualNode.name}` : ''}
        onClose={() => setManualNode(null)}
      >
        {manualNode && (
          <form onSubmit={handleUploadManual} className="space-y-4">
            <label className="block space-y-1.5">
              <span className="text-xs font-medium text-[var(--text-secondary)]">证书链 PEM (Fullchain)</span>
              <textarea
                rows={5}
                value={certPEM}
                onChange={(e) => setCertPEM(e.target.value)}
                placeholder="-----BEGIN CERTIFICATE-----"
                className="w-full px-3 py-2 rounded-lg text-xs font-mono-num bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[var(--text-primary)] focus:outline-none focus:border-[var(--border-strong)]"
                required
              />
            </label>
            <label className="block space-y-1.5">
              <span className="text-xs font-medium text-[var(--text-secondary)]">私钥 PEM (Private Key)</span>
              <textarea
                rows={5}
                value={keyPEM}
                onChange={(e) => setKeyPEM(e.target.value)}
                placeholder="-----BEGIN PRIVATE KEY-----"
                className="w-full px-3 py-2 rounded-lg text-xs font-mono-num bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[var(--text-primary)] focus:outline-none focus:border-[var(--border-strong)]"
                required
              />
            </label>
            {manualErr && (
              <div className="px-3 py-2 rounded-lg text-xs bg-[var(--status-err-bg)] text-[var(--status-err)]">
                {manualErr}
              </div>
            )}
            <div className="flex justify-end gap-2">
              <Button type="button" variant="secondary" onClick={() => setManualNode(null)}>
                取消
              </Button>
              <Button type="submit" disabled={manualSaving}>
                {manualSaving ? '导入中...' : '保存并下发至节点'}
              </Button>
            </div>
          </form>
        )}
      </Modal>
    </div>
  );
}
