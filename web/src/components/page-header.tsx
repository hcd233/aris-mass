"use client";

import type { ReactNode } from "react";

/** 控制台页面标题（h1）的唯一字号/字重定义；自带布局的页头（dashboard、monitor）直接复用。 */
export const PAGE_TITLE_CLASS =
  "motion-title font-display text-2xl font-semibold tracking-tight text-foreground md:text-3xl";

interface PageHeaderProps {
  title: ReactNode;
  description?: ReactNode;
  /** 右侧操作区（按钮/弹窗触发器），可选 */
  actions?: ReactNode;
}

// 侧栏与操作区都占宽，按剩余空间换行，避免平板上标题被挤成单字列。
export function PageHeader({ title, description, actions }: PageHeaderProps) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-4">
      <div className="min-w-0 flex-1 basis-full md:basis-72">
        <h1 className={PAGE_TITLE_CLASS}>{title}</h1>
        {description && (
          <p className="mt-1.5 max-w-prose text-sm leading-relaxed text-pretty text-muted-foreground">
            {description}
          </p>
        )}
      </div>
      {actions && <div className="min-w-0 max-w-full max-md:w-full">{actions}</div>}
    </div>
  );
}
