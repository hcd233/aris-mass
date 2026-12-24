"use client";

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { AUTH_EXPIRED_EVENT, api } from "./api-client";
import { clearAgentSelection } from "./agent-selection";
import { refreshSession } from "./api/core";
import { normalizeDemoModules } from "./demo-modules";
import {
  clearTokens,
  getAccessToken,
  getRefreshToken,
  getSessionVersion,
  isTokenChange,
  saveTokens,
} from "./token-store";
import type { DemoModule, DetailedUser, OAuth2Provider } from "./types";

interface AuthContextValue {
  user: DetailedUser | null;
  accessToken: string | null;
  sessionVersion: number | null;
  isLoading: boolean;
  login: (provider: OAuth2Provider) => Promise<string | null>;
  handleCallback: (accessToken: string, refreshToken: string) => Promise<boolean>;
  retryUser: () => Promise<boolean>;
  logout: () => void;
  applyProfileName: (updated: DetailedUser) => void;
  isAdmin: () => boolean;
  isUser: () => boolean;
  isDemo: () => boolean;
  /** demo 用户可访问的模块（非 demo 用户为 null） */
  demoModules: DemoModule[] | null;
  isModuleOpen: (module: DemoModule) => boolean;
}

const AuthContext = createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<DetailedUser | null>(null);
  const [accessToken, setAccessToken] = useState<string | null>(getAccessToken);
  const [isLoading, setIsLoading] = useState(true);
  const [demoModules, setDemoModules] = useState<DemoModule[] | null>(null);
  const initRan = useRef(false);

  // 客户端导航会保留 Provider。旧会话的成功、失败及 Demo 配置都不能写入新会话。
  const session = useRef(getSessionVersion());
  const [sessionVersion, setSessionVersion] = useState<number | null>(null);
  const confirmedUser = useRef<number | null>(null);
  const fetchUser = useCallback(async () => {
    const version = session.current;
    const current = () => version === session.current && version === getSessionVersion();
    try {
      const { user } = await api.getCurrentUser();
      if (!current()) return false;
      let modules: DemoModule[] | null = null;
      if (user?.permission === "demo") {
        try {
          const { config } = await api.getDemoConfig();
          modules = normalizeDemoModules(config?.modules);
        } catch {
          modules = [];
        }
      }
      if (!current()) return false;
      const token = getAccessToken();
      if (token && user) {
        if (confirmedUser.current !== null && confirmedUser.current !== user.id) {
          clearAgentSelection(confirmedUser.current);
        }
        confirmedUser.current = user.id;
      }
      setAccessToken(token);
      setSessionVersion(token && user ? version : null);
      setUser(token ? (user ?? null) : null);
      setDemoModules(token ? modules : null);
      return !!(user && token);
    } catch {
      if (current()) {
        setSessionVersion(null);
        setUser(null);
        setDemoModules(null);
      }
      return false;
    }
  }, []);

  /* eslint-disable react-hooks/set-state-in-effect -- Auth initialization requires setting state from localStorage on mount */
  useEffect(() => {
    if (initRan.current) return;
    initRan.current = true;

    const version = session.current;
    const finishInit = () => {
      if (version === session.current) setIsLoading(false);
    };
    const storedAccess = getAccessToken();
    const storedRefresh = getRefreshToken();

    if (storedAccess) {
      fetchUser().finally(finishInit);
    } else if (storedRefresh) {
      refreshSession()
        .then(() => version === session.current && fetchUser())
        .catch(() => {
          // 临时故障保留 refresh token；只有鉴权层确认失效才清理凭据。
        })
        .finally(finishInit);
    } else {
      setIsLoading(false);
    }
  }, [fetchUser]);
  /* eslint-enable react-hooks/set-state-in-effect */

  const login = useCallback(async (provider: OAuth2Provider): Promise<string | null> => {
    try {
      const rsp = await api.oauth2Login(provider);
      return rsp.redirectURL ?? null;
    } catch (err) {
      console.error("[Auth] Login error", err);
      return null;
    }
  }, []);

  const handleCallback = useCallback(
    async (newAccessToken: string, newRefreshToken: string) => {
      saveTokens({ accessToken: newAccessToken, refreshToken: newRefreshToken });
      const version = (session.current = getSessionVersion());
      setSessionVersion(null);
      setUser(null);
      setDemoModules(null);
      setAccessToken(newAccessToken);
      try {
        return await fetchUser();
      } finally {
        if (version === session.current) setIsLoading(false);
      }
    },
    [fetchUser],
  );

  const resetSession = useCallback(() => {
    session.current = getSessionVersion();
    setSessionVersion(null);
    if (confirmedUser.current !== null) clearAgentSelection(confirmedUser.current);
    confirmedUser.current = null;
    setIsLoading(false);
    setAccessToken(null);
    setUser(null);
    setDemoModules(null);
  }, []);

  const logout = useCallback(() => {
    clearTokens();
    resetSession();
  }, [resetSession]);

  // api-client 在确认凭据失效时清 storage 并广播；同步清 React 内存态，
  // 否则守卫仍按「已登录」渲染，后续每个请求都会再触发一次 401。
  useEffect(() => {
    let recheck: number | undefined;
    const onStorage = (event: StorageEvent) => {
      // 登录页和已退出的标签页不接管其他页面的登录流程。
      if ((!accessToken && !isLoading) || !isTokenChange(event)) return;
      const version = getSessionVersion();
      if (version === session.current) return;
      window.clearTimeout(recheck);
      if (!getAccessToken()) {
        resetSession();
        return;
      }
      session.current = version;
      setSessionVersion(null);
      // 同一轮登录和续期会分别写入两把令牌，先停用读者，再合并相邻的通知。
      recheck = window.setTimeout(() => {
        if (version !== session.current || version !== getSessionVersion()) return;
        void fetchUser().finally(() => {
          if (version === session.current) setIsLoading(false);
        });
      });
    };
    window.addEventListener(AUTH_EXPIRED_EVENT, resetSession);
    window.addEventListener("storage", onStorage);
    return () => {
      window.removeEventListener(AUTH_EXPIRED_EVENT, resetSession);
      window.removeEventListener("storage", onStorage);
      window.clearTimeout(recheck);
    };
  }, [resetSession, fetchUser, accessToken, isLoading]);

  // demo 授权是登录时的一次性快照；回到前台时重新拉取，避免管理员关闭模块后
  // 长开标签页仍显示「可进入」而后端已拒绝。
  useEffect(() => {
    if (user?.permission !== "demo") return;
    const refreshOnVisible = () => {
      if (document.visibilityState !== "visible") return;
      const version = session.current;
      void api
        .getDemoConfig()
        .then((rsp) => {
          if (version === session.current && version === getSessionVersion())
            setDemoModules(normalizeDemoModules(rsp.config?.modules));
        })
        .catch(() => {
          // 读取失败保持当前快照，登录时的 fail-closed 逻辑仍然生效
        });
    };
    document.addEventListener("visibilitychange", refreshOnVisible);
    return () => document.removeEventListener("visibilitychange", refreshOnVisible);
  }, [user?.permission]);

  const isAdmin = useCallback(() => user?.permission === "admin", [user]);
  const isUser = useCallback(
    () => user?.permission === "user" || user?.permission === "admin",
    [user],
  );
  const isDemo = useCallback(() => user?.permission === "demo", [user]);
  const isModuleOpen = useCallback(
    (module: DemoModule) => demoModules?.includes(module) ?? false,
    [demoModules],
  );

  return (
    <AuthContext.Provider
      value={{
        user,
        accessToken,
        sessionVersion,
        isLoading,
        login,
        handleCallback,
        retryUser: fetchUser,
        logout,
        applyProfileName: (updated) => {
          setUser((current) =>
            current?.id === updated.id ? { ...current, name: updated.name } : current,
          );
        },
        isAdmin,
        isUser,
        isDemo,
        demoModules,
        isModuleOpen,
      }}
    >
      {children}
    </AuthContext.Provider>
  );
}

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) {
    throw new Error("useAuth must be used within an AuthProvider");
  }
  return ctx;
}

export { AuthContext };
