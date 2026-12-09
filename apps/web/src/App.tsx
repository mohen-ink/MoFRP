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
  Pencil,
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
  const { api, user, loading, dark, toggleDark, setSession, logout } = useAuth();
  const [nav, setNav] = useState<NavKey>('dashboard');
  const [pwdOpen, setPwdOpen] = useState(false);
  const [oldPwd, setOldPwd] = useState('');
  const [newPwd, setNewPwd] = useState('');
  const [pwdErr, setPwdErr] = useState('');
  const [profileOpen, setProfileOpen] = useState(false);
  const [newUsername, setNewUsername] = useState('');
  const [profileErr, setProfileErr] = useState('');
  const [savingProfile, setSavingProfile] = useState(false);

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

  const openProfileModal = () => {
    setNewUsername(user.username);
    setProfileErr('');
    setProfileOpen(true);
  };

  const handleUpdateUsername = async (e: React.FormEvent) => {
    e.preventDefault();
    setProfileErr('');
    const trimmed = newUsername.trim();
    if (trimmed.length < 3 || trimmed.length > 32) {
      setProfileErr('用户名长度需为 3-32 个字符');
      return;
    }
    setSavingProfile(true);
    try {
      const res = await api.updateProfile(trimmed);
      setSession(res.token, res.user);
      setProfileOpen(false);
    } catch (e: any) {
      setProfileErr(e?.message || '修改失败');
    } finally {
      setSavingProfile(false);
    }
  };

  return (
    <div className="h-screen overflow-hidden flex bg-[var(--bg-canvas)] text-[var(--text-primary)]">
      {/* Minimalist Neutral Sidebar */}
      <aside className="w-[224px] shrink-0 h-full border-r border-[var(--border-subtle)] bg-[var(--bg-surface)] flex flex-col justify-between p-3.5">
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
          <div className="flex items-center justify-between px-1 gap-1">
            <button
              type="button"
              onClick={openProfileModal}
              title="点击修改用户名"
              className="group min-w-0 flex-1 text-left px-1.5 py-1 rounded-lg hover:bg-[var(--bg-subtle)] transition-colors cursor-pointer"
            >
              <div className="flex items-center gap-1">
                <span className="text-xs font-medium truncate">{user.username}</span>
                <Pencil className="w-3 h-3 shrink-0 text-[var(--text-muted)] opacity-60 group-hover:opacity-100" />
              </div>
              <div className="text-[10px] text-[var(--text-muted)]">
                {isAdmin ? 'Administrator' : 'Member'}
              </div>
            </button>
            <div className="flex items-center gap-0.5 shrink-0">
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

      <Modal open={profileOpen} title="修改用户名" onClose={() => setProfileOpen(false)} width="max-w-sm">
        <form onSubmit={handleUpdateUsername} className="space-y-4">
          <Input
            label="新用户名（3-32 位字符）"
            value={newUsername}
            onChange={(e) => setNewUsername(e.target.value)}
            minLength={3}
            maxLength={32}
            hint="修改后下次登录请使用新用户名"
            required
          />
          {profileErr && (
            <div className="px-3 py-2 rounded-lg text-xs bg-[var(--status-err-bg)] text-[var(--status-err)]">
              {profileErr}
            </div>
          )}
          <div className="flex justify-end gap-2">
            <Button type="button" variant="secondary" onClick={() => setProfileOpen(false)}>
              取消
            </Button>
            <Button type="submit" disabled={savingProfile}>
              {savingProfile ? '保存中...' : '确认修改'}
            </Button>
          </div>
        </form>
      </Modal>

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
