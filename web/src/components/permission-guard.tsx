"use client";

import { Activity, useEffect, useLayoutEffect, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { useRouter } from "next/navigation";
import { ShieldAlert } from "lucide-react";
import {
  Empty,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from "@/components/ui/empty";
import { RequestTrace } from "@/components/request-trace";
import { useAuth } from "@/lib/auth-context";
import { useT } from "@/lib/i18n";
import { Button } from "@/components/ui/button";
import { getAccessToken, getRefreshToken } from "@/lib/token-store";
import type { DemoModule } from "@/lib/types";

interface PermissionGuardProps {
  children: ReactNode;
  adminOnly?: boolean;
  /** 页面对应的 demo 模块 key；demo 用户仅当该模块开放时放行 */
  module?: DemoModule;
  /** demo 用户直接放行（仅用于 dashboard 布局壳，页面内容各自按 module 守卫） */
  allowDemo?: boolean;
}

function GuardState({ title, description }: { title: string; description: string }) {
  return (
    <div className="page-surface flex min-h-dvh items-center justify-center bg-background px-4">
      <Empty className="max-w-md">
        <EmptyHeader>
          <EmptyMedia variant="icon">
            <ShieldAlert />
          </EmptyMedia>
          <EmptyTitle>{title}</EmptyTitle>
          <EmptyDescription>{description}</EmptyDescription>
        </EmptyHeader>
      </Empty>
    </div>
  );
}

// Activity 会暂停副作用并保留草稿，但挂到 body 的弹窗不在壳的 DOM 子树里。
function SessionPause({ children }: { children: ReactNode }) {
  useLayoutEffect(() => {
    const hideOthers = "[&>:not([data-session-pause])]:hidden!";
    document.body.classList.add(hideOthers);
    return () => document.body.classList.remove(hideOthers);
  }, []);
  if (typeof document === "undefined") return children;
  return createPortal(<div data-session-pause="">{children}</div>, document.body);
}

export function PermissionGuard({
  children,
  adminOnly = false,
  module,
  allowDemo = false,
}: PermissionGuardProps) {
  const {
    user,
    sessionVersion,
    isLoading,
    profileTraceId,
    retryUser,
    isUser,
    isAdmin,
    isDemo,
    isModuleOpen,
  } = useAuth();
  const t = useT();
  const router = useRouter();

  // 身份拉取失败但凭据保留时，留在原页重试，不把暂时故障当作登出。
  const paused = isLoading || sessionVersion === null;
  const canRetry =
    !isLoading && (!user || paused) && Boolean(getAccessToken() || getRefreshToken());
  useEffect(() => {
    if (!isLoading && !user && !canRetry) {
      // replace 而非 push：未登录不该在历史栈里留下受保护页面，避免回退死循环
      router.replace("/login/");
    }
  }, [isLoading, user, canRetry, router]);

  const retry = canRetry ? (
    <div role="alert" className="flex min-h-dvh flex-col items-center justify-center gap-4">
      <p>{t("charts.failed_to_load")}</p>
      <RequestTrace traceId={profileTraceId} />
      <Button onClick={() => void retryUser()}>{t("common.retry")}</Button>
    </div>
  ) : null;
  if (!user) return retry;

  // 续期按原身份恢复；换号或权限变化必须重建整个控制台，包括页面自身的 state。
  const protectedContent = (
    <>
      <Activity key={`${user.id}:${user.permission}`} mode={paused ? "hidden" : "visible"}>
        {children}
      </Activity>
      {paused && allowDemo && <SessionPause>{retry}</SessionPause>}
    </>
  );

  if (isDemo()) {
    // demo 只读受限：布局壳直接放行；页面按模块开放判断（module 未声明视为不开放）
    if (allowDemo || (module && isModuleOpen(module))) {
      return protectedContent;
    }
    return (
      <GuardState
        title={t("permission_guard.access_denied")}
        description={t("permission_guard.demo_denied_desc")}
      />
    );
  }

  if (user.permission === "pending") {
    if (paused) return retry;
    return (
      <div className="flex min-h-dvh items-center justify-center">
        <div className="text-center">
          <h1 className="text-2xl font-bold">{t("permission_guard.access_pending")}</h1>
          <p className="mt-2 text-muted-foreground">{t("permission_guard.access_pending_desc")}</p>
        </div>
      </div>
    );
  }

  if (adminOnly && !isAdmin()) {
    return (
      <GuardState
        title={t("permission_guard.access_denied")}
        description={t("permission_guard.access_denied_desc")}
      />
    );
  }

  if (!isUser()) {
    return null;
  }

  return protectedContent;
}
