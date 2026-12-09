import React, { useState } from 'react';
import {
  LayoutDashboard,
  ArrowLeftRight,
  Server,
  Monitor,
  Users,
  Settings,
  ShieldCheck,
  LogOut,
  Moon,
  Sun,
  KeyRound,
} from 'lucide-react';
import { AuthProvider, useAuth } from './context/AuthContext';
import { LoginPage } from './pages/LoginPage';
import { DashboardPage } from './pages/DashboardPage';
import { TunnelsPage } from './pages/TunnelsPage';
import { NodesPage } from './pages/NodesPage';
import { ClientsPage } from './pages/ClientsPage';
import { UsersPage } from './pages/UsersPage';
import { CertificatesPage } from './pages/CertificatesPage';
import { SettingsPage } from './pages/SettingsPage';
import { Button, Input, Modal } from './components/ui';

type NavKey = 'dashboard' | 'tunnels' | 'nodes' | 'clients' | 'certs' | 'users' | 'settings';

function Shell() {
  const { api, user, loading, dark, toggleDark, logout } = useAuth();
  const [nav, setNav] = useState<NavKey>('dashboard');
  const [pwdOpen, setPwdOpen] = useState(false);
  const [oldPwd, setOldPwd] = useState('');
  const [newPwd, setNewPwd] = useState('');
  const [pwdErr, setPwdErr] = useState('');

  if (loading) {
    return (
      <div className="min-h-screen flex items-center justify-center text-xs text-[var(--text-muted)]">
        加载中...
      </div>
    );
  }
  if (!user) return <LoginPage />;

  const isAdmin = user.role === 'admin';
  const items: { key: NavKey; label: string; icon: React.ReactNode; adminOnly?: boolean }[] = [
    { key: 'dashboard', label: '概览', icon: <LayoutDashboard className="w-4 h-4" /> },
    { key: 'tunnels', label: '隧道', icon: <ArrowLeftRight className="w-4 h-4" /> },
    { key: 'nodes', label: '节点', icon: <Server className="w-4 h-4" /> },
    { key: 'clients', label: '设备', icon: <Monitor className="w-4 h-4" /> },
    { key: 'certs', label: '证书管理', icon: <ShieldCheck className="w-4 h-4" />, adminOnly: true },
    { key: 'users', label: '成员与配额', icon: <Users className="w-4 h-4" />, adminOnly: true },
    { key: 'settings', label: '系统与审计', icon: <Settings className="w-4 h-4" />, adminOnly: true },
  ];

  const handleChangePwd = async (e: React.FormEvent) => {
    e.preventDefault();
    setPwdErr('');
    try {
      await api.changePassword(oldPwd, newPwd);
      setPwdOpen(false);
      setOldPwd('');
      setNewPwd('');
    } catch (e: any) {
      setPwdErr(e?.message || '修改失败');
    }
  };

  return (
    <div className="min-h-screen flex bg-[var(--bg-canvas)] text-[var(--text-primary)]">
      {/* Minimalist Neutral Sidebar */}
      <aside className="w-[224px] shrink-0 border-r border-[var(--border-subtle)] bg-[var(--bg-surface)] flex flex-col justify-between p-3.5">
        <div className="space-y-6">
          <div className="flex items-center gap-2.5 px-2 pt-1">
            <div className="w-7 h-7 rounded-lg bg-[var(--accent-primary)] text-[var(--accent-primary-fg)] flex items-center justify-center font-mono-num text-xs font-semibold">
              MF
            </div>
            <div>
              <div className="text-sm font-semibold tracking-tight leading-none">MoFRP</div>
              <div className="text-[10px] text-[var(--text-muted)] mt-0.5 font-mono-num">
                Control Plane
              </div>
            </div>
          </div>

          <nav className="space-y-0.5">
            {items
              .filter((i) => !i.adminOnly || isAdmin)
              .map((i) => {
                const active = nav === i.key;
                return (
                  <button
                    key={i.key}
                    onClick={() => setNav(i.key)}
                    className={`w-full flex items-center gap-2.5 px-3 py-2 rounded-lg text-[13px] transition-colors cursor-pointer ${
                      active
                        ? 'bg-[var(--bg-subtle)] text-[var(--text-primary)] font-medium'
                        : 'text-[var(--text-secondary)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-subtle)]/60'
                    }`}
                  >
                    {i.icon}
                    <span>{i.label}</span>
                  </button>
                );
              })}
          </nav>
        </div>

        <div className="pt-3 border-t border-[var(--border-subtle)] space-y-2">
          <div className="flex items-center justify-between px-2">
            <div className="min-w-0">
              <div className="text-xs font-medium truncate">{user.username}</div>
              <div className="text-[10px] text-[var(--text-muted)]">
                {isAdmin ? 'Administrator' : 'Member'}
              </div>
            </div>
            <div className="flex items-center gap-0.5">
              <Button variant="ghost" size="icon" onClick={toggleDark} title="浅/深色主题">
                {dark ? <Sun className="w-3.5 h-3.5" /> : <Moon className="w-3.5 h-3.5" />}
              </Button>
              <Button variant="ghost" size="icon" onClick={() => setPwdOpen(true)} title="修改密码">
                <KeyRound className="w-3.5 h-3.5" />
              </Button>
              <Button variant="ghost" size="icon" onClick={logout} title="退出登录">
                <LogOut className="w-3.5 h-3.5" />
              </Button>
            </div>
          </div>
        </div>
      </aside>

      {/* Main Content */}
      <main className="flex-1 min-w-0 overflow-y-auto">
        <div className="max-w-6xl mx-auto px-6 py-7">
          {nav === 'dashboard' && <DashboardPage />}
          {nav === 'tunnels' && <TunnelsPage />}
          {nav === 'nodes' && <NodesPage />}
          {nav === 'clients' && <ClientsPage />}
          {nav === 'certs' && isAdmin && <CertificatesPage />}
          {nav === 'users' && isAdmin && <UsersPage />}
          {nav === 'settings' && isAdmin && <SettingsPage />}
        </div>
      </main>

      <Modal open={pwdOpen} title="修改登录密码" onClose={() => setPwdOpen(false)} width="max-w-sm">
        <form onSubmit={handleChangePwd} className="space-y-4">
          <Input
            label="当前密码"
            type="password"
            value={oldPwd}
            onChange={(e) => setOldPwd(e.target.value)}
            required
          />
          <Input
            label="新密码（至少 6 位）"
            type="password"
            value={newPwd}
            onChange={(e) => setNewPwd(e.target.value)}
            required
          />
          {pwdErr && (
            <div className="px-3 py-2 rounded-lg text-xs bg-[var(--status-err-bg)] text-[var(--status-err)]">
              {pwdErr}
            </div>
          )}
          <div className="flex justify-end gap-2">
            <Button type="button" variant="secondary" onClick={() => setPwdOpen(false)}>
              取消
            </Button>
            <Button type="submit">确认修改</Button>
          </div>
        </form>
      </Modal>
    </div>
  );
}

export default function App() {
  return (
    <AuthProvider>
      <Shell />
    </AuthProvider>
  );
}
