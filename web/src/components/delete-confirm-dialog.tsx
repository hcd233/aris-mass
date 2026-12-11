"use client";

import { AlertTriangle } from "lucide-react";
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { GlassSlideToConfirm } from "@/components/liquid-glass/glass-slide-to-confirm";
import { useT } from "@/lib/i18n";
import { useMotionTier } from "@/lib/motion/tier-store";

interface DeleteConfirmDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** 对话框标题（调用方本地化） */
  title: string;
  /** 警示描述文本 */
  description: string;
  /** 确认动作名，如「删除」「撤销」；滑动条把它写成「滑动以{动作}」 */
  confirmLabel: string;
  /** 执行中按钮文字；缺省时执行中也显示 confirmLabel */
  loadingLabel?: string;
  /** 异步执行进行中：禁用取消并拦截关闭 */
  loading?: boolean;
  /** 返回 promise 时滑动条停在 pending，直到它落定；抛错则滑块弹回可重试 */
  onConfirm: () => unknown;
}

/** 全站统一的删除/撤销二次确认对话框。 */
export function DeleteConfirmDialog({
  open,
  onOpenChange,
  title,
  description,
  confirmLabel,
  loadingLabel,
  loading = false,
  onConfirm,
}: DeleteConfirmDialogProps) {
  const t = useT();
  // 玻璃套件只认系统的 prefers-reduced-motion；应用内手动选 still 时退回普通按钮
  const tier = useMotionTier();
  return (
    <AlertDialog
      open={open}
      onOpenChange={(next) => {
        // 执行中不接受 Esc / 遮罩 / 取消关闭：避免请求还在飞、弹窗已消失，
        // loading 文案与失败重试路径全部不可见。
        if (loading && !next) return;
        onOpenChange(next);
      }}
    >
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle className="flex items-center gap-2">
            <AlertTriangle className="size-5 text-destructive" />
            {title}
          </AlertDialogTitle>
          <AlertDialogDescription className="break-words">{description}</AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter stack>
          <AlertDialogCancel disabled={loading}>{t("common.cancel")}</AlertDialogCancel>
          {tier === "still" ? (
            <Button variant="destructive" onClick={onConfirm} disabled={loading}>
              {loading && loadingLabel ? loadingLabel : confirmLabel}
            </Button>
          ) : (
            <div className="w-full sm:max-w-56">
              <GlassSlideToConfirm
                size="sm"
                disabled={loading}
                fillClassName="bg-destructive text-white"
                pendingLabel={loadingLabel ?? confirmLabel}
                errorLabel={t("common.slide_retry")}
                onConfirm={onConfirm}
              >
                {t("common.slide_to").replace("{action}", confirmLabel)}
              </GlassSlideToConfirm>
            </div>
          )}
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
