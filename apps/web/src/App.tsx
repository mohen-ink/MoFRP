import React, { useCallback, useEffect, useMemo, useState } from 'react';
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
  ChevronDown,
  ChevronRight,
  User as UserIcon,
} from 'lucide-react';
import type { Tunnel, User } from '@mofrp/shared';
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
  const { api, user, loading, dark, toggleDark, setSession, logout, wsTick } = useAuth();
  const [nav, setNav] = useState<NavKey>('dashboard');
  const [selectedTunnelUserId, setSelectedTunnelUserId] = useState<number | null>(null);
  const [tunnelsMenuOpen, setTunnelsMenuOpen] = useState(true);
  const [allUsers, setAllUsers] = useState<User[]>([]);
  const [allTunnels, setAllTunnels] = useState<Tunnel[]>([]);
  const [pwdOpen, setPwdOpen] = useState(false);
  const [oldPwd, setOldPwd] = useState('');
  const [newPwd, setNewPwd] = useState('');
  const [pwdErr, setPwdErr] = useState('');
  const [profileOpen, setProfileOpen] = useState(false);
  const [newUsername, setNewUsername] = useState('');
  const [profileErr, setProfileErr] = useState('');
  const [savingProfile, setSavingProfile] = useState(false);

  const isAdmin = user?.role === 'admin';

  const loadSidebarTunnelGroups = useCallback(async () => {
    if (!user || !isAdmin) return;
    try {
      const [uRes, tRes] = await Promise.all([api.listUsers(), api.listTunnels()]);
      setAllUsers(uRes.users || []);
      setAllTunnels(tRes.tunnels || []);
    } catch {
      // ignore transient errors
    }
  }, [api, user, isAdmin]);

  useEffect(() => {
    loadSidebarTunnelGroups();
  }, [loadSidebarTunnelGroups, wsTick]);

  const userTunnelGroups = useMemo(() => {
    if (!isAdmin) return [];
    const counts = new Map<number, number>();
    for (const t of allTunnels) {
      counts.set(t.user_id, (counts.get(t.user_id) || 0) + 1);
    }
    const list = allUsers.map((u) => ({
      id: u.id,
      username: u.username,
      isSelf: u.id === user?.id,
      count: counts.get(u.id) || 0,
    }));
    // Include any orphan user_id present in tunnels just in case
    for (const t of allTunnels) {
      if (!list.some((item) => item.id === t.user_id)) {
        list.push({
          id: t.user_id,
          username: t.user?.username || `用户 #${t.user_id}`,
          isSelf: t.user_id === user?.id,
          count: counts.get(t.user_id) || 0,
        });
      }
    }
    return list;
  }, [allUsers, allTunnels, isAdmin, user?.id]);

  if (loading) {
    return (
      <div className="min-h-screen flex items-center justify-center text-xs text-[var(--text-muted)]">
        加载中...
      </div>
    );
  }
  if (!user) return <LoginPage />;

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
      loadSidebarTunnelGroups();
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
        <div className="flex flex-col min-h-0 flex-1 space-y-6">
          <div className="flex items-center gap-2.5 px-2 pt-1 shrink-0">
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

          <nav className="space-y-0.5 overflow-y-auto flex-1 min-h-0 pr-0.5">
            {items
              .filter((i) => !i.adminOnly || isAdmin)
              .map((i) => {
                if (i.key === 'tunnels' && isAdmin) {
                  const isAllActive = nav === 'tunnels' && selectedTunnelUserId === null;
                  return (
                    <div key={i.key} className="space-y-0.5">
                      <div className="flex items-center gap-0.5">
                        <button
                          onClick={() => {
                            setNav('tunnels');
                            setSelectedTunnelUserId(null);
                            setTunnelsMenuOpen(true);
                          }}
                          className={`flex-1 flex items-center justify-between gap-2 px-3 py-2 rounded-lg text-[13px] transition-colors cursor-pointer ${
                            isAllActive
                              ? 'bg-[var(--bg-subtle)] text-[var(--text-primary)] font-medium'
                              : 'text-[var(--text-secondary)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-subtle)]/60'
                          }`}
                        >
                          <span className="flex items-center gap-2.5">
                            {i.icon}
                            <span>{i.label}</span>
                          </span>
                          <span className="font-mono-num text-[11px] text-[var(--text-muted)]">
                            {allTunnels.length}
                          </span>
                        </button>
                        <button
                          type="button"
                          onClick={() => setTunnelsMenuOpen((v) => !v)}
                          title={tunnelsMenuOpen ? '收起用户分组' : '展开用户分组'}
                          className="p-1.5 rounded-lg text-[var(--text-muted)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-subtle)]/60 cursor-pointer"
                        >
                          {tunnelsMenuOpen ? (
                            <ChevronDown className="w-3.5 h-3.5" />
                          ) : (
                            <ChevronRight className="w-3.5 h-3.5" />
                          )}
                        </button>
                      </div>

                      {tunnelsMenuOpen && (
                        <div className="ml-3 pl-2.5 border-l border-[var(--border-subtle)] space-y-0.5 py-0.5">
                          <button
                            type="button"
                            onClick={() => {
                              setNav('tunnels');
                              setSelectedTunnelUserId(null);
                            }}
                            className={`w-full flex items-center justify-between gap-2 px-2.5 py-1.5 rounded-md text-xs transition-colors cursor-pointer ${
                              isAllActive
                                ? 'bg-[var(--bg-subtle)] text-[var(--text-primary)] font-medium'
                                : 'text-[var(--text-secondary)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-subtle)]/60'
                            }`}
                          >
                            <span className="truncate">全部用户</span>
                            <span className="font-mono-num text-[10px] text-[var(--text-muted)]">
                              {allTunnels.length}
                            </span>
                          </button>

                          {userTunnelGroups.map((g) => {
                            const active = nav === 'tunnels' && selectedTunnelUserId === g.id;
                            return (
                              <button
                                key={g.id}
                                type="button"
                                onClick={() => {
                                  setNav('tunnels');
                                  setSelectedTunnelUserId(g.id);
                                }}
                                className={`w-full flex items-center justify-between gap-2 px-2.5 py-1.5 rounded-md text-xs transition-colors cursor-pointer ${
                                  active
                                    ? 'bg-[var(--bg-subtle)] text-[var(--text-primary)] font-medium'
                                    : 'text-[var(--text-secondary)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-subtle)]/60'
                                }`}
                              >
                                <span className="flex items-center gap-1.5 min-w-0">
                                  <UserIcon className="w-3 h-3 shrink-0 opacity-70" />
                                  <span className="truncate">{g.username}</span>
                                  {g.isSelf && (
                                    <span className="text-[10px] text-[var(--text-muted)] shrink-0">
                                      (我)
                                    </span>
                                  )}
                                </span>
                                <span className="font-mono-num text-[10px] text-[var(--text-muted)] shrink-0">
                                  {g.count}
                                </span>
                              </button>
                            );
                          })}
                        </div>
                      )}
                    </div>
                  );
                }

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

        <div className="pt-3 border-t border-[var(--border-subtle)] space-y-2 shrink-0">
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
          {nav === 'tunnels' && (
            <TunnelsPage
              selectedUserId={isAdmin ? selectedTunnelUserId : null}
              users={allUsers}
              onSelectUser={isAdmin ? setSelectedTunnelUserId : undefined}
              onTunnelsChanged={loadSidebarTunnelGroups}
            />
          )}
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
