import React, { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react';
import { ApiClient, type User } from '@mofrp/shared';

interface AuthContextValue {
  api: ApiClient;
  user: User | null;
  token: string | null;
  loading: boolean;
  dark: boolean;
  toggleDark: () => void;
  setSession: (token: string, user: User) => void;
  logout: () => void;
  refreshUser: () => Promise<void>;
  wsTick: number;
}

const AuthContext = createContext<AuthContextValue | null>(null);

const TOKEN_KEY = 'mofrp_web_token';
const THEME_KEY = 'mofrp_theme';

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [token, setToken] = useState<string | null>(() => localStorage.getItem(TOKEN_KEY));
  const [user, setUser] = useState<User | null>(null);
  const [loading, setLoading] = useState<boolean>(!!localStorage.getItem(TOKEN_KEY));
  const [wsTick, setWsTick] = useState(0);
  const [dark, setDark] = useState<boolean>(() => localStorage.getItem(THEME_KEY) === 'dark');
  const tokenRef = useRef(token);
  tokenRef.current = token;

  useEffect(() => {
    document.documentElement.classList.toggle('dark', dark);
    localStorage.setItem(THEME_KEY, dark ? 'dark' : 'light');
  }, [dark]);

  const logout = useCallback(() => {
    localStorage.removeItem(TOKEN_KEY);
    setToken(null);
    setUser(null);
  }, []);

  const api = useMemo(
    () =>
      new ApiClient(
        () => '',
        () => tokenRef.current,
        logout
      ),
    [logout]
  );

  const refreshUser = useCallback(async () => {
    if (!tokenRef.current) {
      setLoading(false);
      return;
    }
    try {
      const res = await api.me();
      setUser(res.user);
    } catch {
      logout();
    } finally {
      setLoading(false);
    }
  }, [api, logout]);

  useEffect(() => {
    refreshUser();
  }, [refreshUser]);

  // Real-time UI WebSocket notifications
  useEffect(() => {
    if (!token) return;
    let closed = false;
    let ws: WebSocket | null = null;
    let retryTimer: number | undefined;

    const connect = () => {
      if (closed) return;
      const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
      ws = new WebSocket(`${proto}//${window.location.host}/ws/ui?token=${encodeURIComponent(token)}`);
      ws.onmessage = () => {
        setWsTick((v) => v + 1);
      };
      ws.onclose = () => {
        if (!closed) {
          retryTimer = window.setTimeout(connect, 4000);
        }
      };
    };
    connect();

    return () => {
      closed = true;
      if (retryTimer) window.clearTimeout(retryTimer);
      ws?.close();
    };
  }, [token]);

  const setSession = useCallback((tok: string, u: User) => {
    localStorage.setItem(TOKEN_KEY, tok);
    setToken(tok);
    setUser(u);
  }, []);

  const toggleDark = useCallback(() => setDark((d) => !d), []);

  return (
    <AuthContext.Provider
      value={{ api, user, token, loading, dark, toggleDark, setSession, logout, refreshUser, wsTick }}
    >
      {children}
    </AuthContext.Provider>
  );
}

export function useAuth() {
  const ctx = useContext(AuthContext);
  if (!ctx) throw new Error('useAuth must be inside AuthProvider');
  return ctx;
}
