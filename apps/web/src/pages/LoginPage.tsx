import React, { useEffect, useState } from 'react';
import { Moon, Sun } from 'lucide-react';
import { useAuth } from '../context/AuthContext';
import { Button, Card, Input } from '../components/ui';

export function LoginPage() {
  const { api, setSession, dark, toggleDark } = useAuth();
  const [mode, setMode] = useState<'login' | 'register'>('login');
  const [siteName, setSiteName] = useState('MoFRP');
  const [regMode, setRegMode] = useState<'closed' | 'invite' | 'open'>('closed');

  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [inviteCode, setInviteCode] = useState('');
  const [err, setErr] = useState('');
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    api
      .publicSettings()
      .then((res) => {
        setSiteName(res.site_name || 'MoFRP');
        setRegMode(res.registration_mode || 'closed');
      })
      .catch(() => {});
  }, [api]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setErr('');
    setSubmitting(true);
    try {
      const res =
        mode === 'login'
          ? await api.login(username, password)
          : await api.register(username, password, inviteCode);
      setSession(res.token, res.user);
    } catch (e: any) {
      setErr(e?.message || '操作失败');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="min-h-screen flex flex-col items-center justify-center p-6 bg-[var(--bg-canvas)] relative">
      <button
        onClick={toggleDark}
        className="fixed top-5 right-5 p-2 rounded-lg text-[var(--text-secondary)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-subtle)] cursor-pointer"
        title="切换浅/深色主题"
      >
        {dark ? <Sun className="w-4 h-4" /> : <Moon className="w-4 h-4" />}
      </button>

      <div className="w-full max-w-[380px] space-y-6">
        <div className="space-y-1.5 text-center">
          <div className="inline-flex items-center justify-center w-10 h-10 rounded-xl bg-[var(--accent-primary)] text-[var(--accent-primary-fg)] font-mono-num text-sm font-semibold tracking-tight">
            MF
          </div>
          <h1 className="text-xl font-semibold tracking-tight text-[var(--text-primary)]">
            {siteName}
          </h1>
          <p className="text-xs text-[var(--text-secondary)]">
            {mode === 'login' ? '登录内网穿透控制平面' : '创建新成员账号'}
          </p>
        </div>

        <Card className="p-6">
          <form onSubmit={handleSubmit} className="space-y-4">
            <Input
              label="用户名"
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              placeholder="输入用户名"
              autoFocus
              required
            />
            <Input
              label="密码"
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder="输入密码"
              required
            />
            {mode === 'register' && regMode === 'invite' && (
              <Input
                label="邀请码"
                value={inviteCode}
                onChange={(e) => setInviteCode(e.target.value)}
                placeholder="输入管理员发放的邀请码"
                className="font-mono-num uppercase"
                required
              />
            )}

            {err && (
              <div className="px-3 py-2 rounded-lg text-xs bg-[var(--status-err-bg)] text-[var(--status-err)]">
                {err}
              </div>
            )}

            <Button type="submit" disabled={submitting} className="w-full h-10">
              {submitting ? '请稍候...' : mode === 'login' ? '登录' : '注册并登录'}
            </Button>
          </form>

          {regMode !== 'closed' && (
            <div className="mt-4 pt-4 border-t border-[var(--border-subtle)] text-center">
              <button
                type="button"
                onClick={() => {
                  setMode(mode === 'login' ? 'register' : 'login');
                  setErr('');
                }}
                className="text-xs text-[var(--text-secondary)] hover:text-[var(--text-primary)] cursor-pointer"
              >
                {mode === 'login' ? '还没有账号？立即注册' : '已有账号？返回登录'}
              </button>
            </div>
          )}
        </Card>

        <p className="text-center text-[11px] text-[var(--text-muted)]">
          Zero-Config In-Memory FRP Control Plane
        </p>
      </div>
    </div>
  );
}
