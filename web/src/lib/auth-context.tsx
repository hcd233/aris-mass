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
import { flushSync } from "react-dom";
import { AUTH_EXPIRED_EVENT, api } from "./api-client";
import { clearAgentSelection } from "./agent-selection";
import { parseError } from "./api-errors";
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
  profileTraceId?: string;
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
  const [profileTraceId, setProfileTraceId] = useState<string>();
  const [demoModules, setDemoModules] = useState<DemoModule[] | null>(null);
  const initRan = useRef(false);

  // 客户端导航会保留 Provider。旧会话的成功、失败及 Demo 配置都不能写入新会话。
  const session = useRef(getSessionVersion());
  const [sessionVersion, setSessionVersion] = useState<number | null>(null);
  const confirmedUser = useRef<number | null>(null);
  const fetchUser = useCallback(async () => {
    // 仅有 refresh 凭据的冷启失败后，等待手动重试期间可能错过其他标签的换号通知。
    const version = getSessionVersion();
    session.current = version;
    const current = () => version === session.current && version === getSessionVersion();
    setProfileTraceId(undefined);
    setIsLoading(true);
    try {
      if (!getAccessToken()) {
        if (!getRefreshToken()) return false;
        await refreshSession();
        if (!current()) return false;
      }
      const { user } = await api.getCurrentUser();
      if (!current() || !user?.id) return false;
      let modules: DemoModule[] | null = null;
      if (user.permission === "demo") {
        try {
          const { config } = await api.getDemoConfig();
          modules = normalizeDemoModules(config?.modules);
        } catch {
          modules = [];
        }
      }
      const token = getAccessToken();
      if (!current() || !token) return false;
      if (confirmedUser.current !== null && confirmedUser.current !== user.id) {
        clearAgentSelection(confirmedUser.current);
      }
      confirmedUser.current = user.id;
      setAccessToken(token);
      setSessionVersion(version);
      setUser(user);
      setDemoModules(modules);
      return true;
    } catch (err) {
      if (current()) setProfileTraceId(parseError(err).traceId);
      // 明确失效由 AUTH_EXPIRED_EVENT 清理；暂时失败时保护区保持暂停，允许原地重试。
      return false;
    } finally {
      if (current()) setIsLoading(false);
    }
  }, []);

  useEffect(() => {
    if (initRan.current) return;
    initRan.current = true;
    void fetchUser();
  }, [fetchUser]);

  const login = useCallback(async (provider: OAuth2Provider): Promise<string | null> => {
    const rsp = await api.oauth2Login(provider);
    return rsp.redirectURL ?? null;
  }, []);

  const handleCallback = useCallback(
    async (newAccessToken: string, newRefreshToken: string) => {
      saveTokens({ accessToken: newAccessToken, refreshToken: newRefreshToken });
      setSessionVersion(null);
      setUser(null);
      setDemoModules(null);
      setAccessToken(newAccessToken);
      return fetchUser();
    },
    [fetchUser],
  );

  const resetSession = useCallback(() => {
    setProfileTraceId(undefined);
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
  const syncStorage = Boolean(accessToken) || isLoading;
  useEffect(() => {
    let recheck: number | undefined;
    const onStorage = (event: StorageEvent) => {
      // 登录页和已退出的标签页不接管其他页面的登录流程。
      if (!syncStorage || !isTokenChange(event)) return;
      const version = getSessionVersion();
      if (version === session.current) return;
      window.clearTimeout(recheck);
      if (!getAccessToken()) {
        resetSession();
        return;
      }
      session.current = version;
      flushSync(() => {
        setProfileTraceId(undefined);
        setSessionVersion(null);
        setIsLoading(true);
      });
      // 同一轮登录和续期会分别写入两把令牌，先停用读者，再合并相邻的通知。
      recheck = window.setTimeout(() => {
        if (version !== session.current || version !== getSessionVersion()) return;
        void fetchUser();
      });
    };
    window.addEventListener(AUTH_EXPIRED_EVENT, resetSession);
    window.addEventListener("storage", onStorage);
    return () => {
      window.removeEventListener(AUTH_EXPIRED_EVENT, resetSession);
      window.removeEventListener("storage", onStorage);
      window.clearTimeout(recheck);
    };
  }, [resetSession, fetchUser, syncStorage]);

  // demo 授权是登录时的一次性快照；回到前台时重新拉取，避免管理员关闭模块后
  // 长开标签页仍显示「可进入」而后端已拒绝。
  useEffect(() => {
    if (sessionVersion === null || user?.permission !== "demo") return;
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
  }, [sessionVersion, user?.permission]);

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
        profileTraceId,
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
