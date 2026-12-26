"use client";

import { useEffect, useRef, useState } from "react";
import { Check, Ellipsis, Pencil, Trash2, X } from "lucide-react";
import { RequestTrace } from "@/components/request-trace";
import { showErrorToast } from "@/lib/api-error-handler";
import { targetKey } from "./selection";
import { DeleteConfirmDialog } from "@/components/delete-confirm-dialog";
import { TruncatedText } from "@/components/truncated-text";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { useI18n } from "@/lib/i18n";
import { AGENT_TASK_REASONS } from "@/lib/types";
import { cn, formatRelativeTime } from "@/lib/utils";
import { buildTask, harnessNames, isSubmitKey, validTitle } from "./actions";
import { canSubmit, machineChoices, rowIssue, type CatalogRow } from "./catalog";
import { isGeneration } from "./recovery";
import type { AgentSessionView } from "./use-agent-session";

export function SessionRow({
  view,
  row,
  active,
  path,
  onPick,
}: {
  view: AgentSessionView;
  row: CatalogRow;
  active: boolean;
  path?: string;
  onPick: () => void;
}) {
  const { t, locale } = useI18n();
  const { selection, session, task, title } = row;
  const issue = rowIssue(view, selection);
  const notice = issue && (
    <div
      role="status"
      className="flex w-full items-center gap-1 py-1 pr-1 pl-5 text-xs text-muted-foreground"
    >
      <span className="min-w-0 flex-1 wrap-anywhere">
        {t(
          issue === "inspect" || issue === "verifying" ? "agent." + issue : "agent.reason_" + issue,
        )}
        <RequestTrace traceId={view.rowIssues?.get(targetKey(selection))?.traceId} />
      </span>
      <Button type="button" size="xs" variant="outline" onClick={() => void view.refresh()}>
        {t("common.refresh")}
      </Button>
    </div>
  );
  const [editing, setEditing] = useState<string | null>(null);
  const [menuOpen, setMenuOpen] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [pending, setPending] = useState(false);
  const more = useRef<HTMLButtonElement>(null);
  const field = useRef<HTMLInputElement>(null);
  const isEditing = editing !== null;
  useEffect(() => {
    if (!isEditing) return;
    // 等行菜单的焦点还原结束，避免触控设备选中原名后又跳回外层按钮。
    const frame = requestAnimationFrame(() => {
      field.current?.focus();
      field.current?.select();
    });
    return () => cancelAnimationFrame(frame);
  }, [isEditing]);

  const label =
    title ||
    (selection.sessionId
      ? t("agent.untitled")
      : t("agent.creating") + " · " + selection.taskId?.slice(0, 8));
  const suffix = task
    ? t(
        task.state === "queued"
          ? "agent.queued_row"
          : isGeneration(task)
            ? "agent.running"
            : "agent.busy",
      )
    : session?.busy
      ? t("agent.busy")
      : session
        ? formatRelativeTime(session.updatedAt, locale)
        : "";

  function end() {
    setEditing(null);
    setDeleting(false);
    requestAnimationFrame(() => more.current?.focus({ preventScroll: true }));
  }

  async function submit(action: "rename" | "archive") {
    if (pending || !canSubmit(view, { ...selection, action })) return;
    if (action === "rename" && (editing === null || !validTitle(editing, title))) return;
    setPending(true);
    try {
      const intent = action === "rename" ? { action, title: editing! } : { action };
      await view.submit(buildTask(selection, intent, crypto.randomUUID()));
      end();
    } catch (error) {
      if (error instanceof Error && error.name === "AbortError") return;
      const reason = AGENT_TASK_REASONS.find((r) => error instanceof Error && error.message === r);
      showErrorToast(error, {
        description: t(reason ? "agent.reason_" + reason : "agent.action_failed"),
      });
    } finally {
      setPending(false);
    }
  }

  if (isEditing) {
    const valid = validTitle(editing);
    const canSave =
      valid &&
      editing.trim() !== title?.trim() &&
      !pending &&
      canSubmit(view, { ...selection, action: "rename" });
    return (
      <div
        data-session-row={selection.sessionId}
        role="group"
        aria-label={t("agent.rename")}
        className="flex min-w-0 flex-col gap-1"
        onKeyDown={(event) => {
          event.stopPropagation();
          if (event.nativeEvent.isComposing || pending) return;
          if (event.key === "Escape") {
            event.preventDefault();
            end();
          } else if (event.target === field.current && isSubmitKey(event)) {
            event.preventDefault();
            if (canSave) void submit("rename");
          }
        }}
      >
        <div className="flex h-9 min-w-0 items-center gap-1 rounded-xl bg-muted/80 pr-1 pl-5 pointer-coarse:h-11">
          <Input
            ref={field}
            aria-label={t("agent.session_name")}
            value={editing}
            autoComplete="off"
            readOnly={pending}
            aria-invalid={!valid}
            onChange={(event) => setEditing(event.target.value)}
            className="h-8 min-w-0 flex-1 rounded-lg border-ring/60 px-2 text-[13px] focus-visible:ring-1 pointer-coarse:h-9"
          />
          <Button
            type="button"
            size="icon-xs"
            variant="ghost"
            aria-label={t("agent.save_name")}
            className="rounded-full text-primary-ink pointer-coarse:size-9"
            disabled={!canSave}
            onClick={() => void submit("rename")}
          >
            <Check aria-hidden />
          </Button>
          <Button
            type="button"
            size="icon-xs"
            variant="ghost"
            aria-label={t("agent.cancel_rename")}
            className="rounded-full text-muted-foreground pointer-coarse:size-9"
            disabled={pending}
            onClick={end}
          >
            <X aria-hidden />
          </Button>
        </div>
        {!valid && (
          <p role="alert" className="px-5 text-xs text-destructive">
            {t("agent.invalid_name")}
          </p>
        )}
        {notice}
      </div>
    );
  }

  const disabled = !!issue || !!task || session?.busy || (active && view.busy);
  // 暂停时让出弹窗，用户才能操作外面的重新连接和人工核对按钮。
  if (
    deleting &&
    (issue ||
      (active &&
        (view.status === "paused" || view.status === "inspect" || view.status === "verifying")))
  )
    setDeleting(false);
  const machine =
    deleting &&
    machineChoices(view.machines).find(({ machine }) => machine.machineId === selection.machineId);
  return (
    <div
      data-session-row={selection.sessionId ?? selection.taskId}
      className={cn(
        "flex min-w-0 flex-wrap items-center rounded-xl pr-1 hover:bg-foreground/5 has-[[aria-expanded=true]]:bg-foreground/5",
        active && "bg-muted hover:bg-muted moonshot:bg-foreground/10",
      )}
    >
      <Button
        type="button"
        data-choice=""
        aria-current={active || undefined}
        variant="ghost"
        onClick={onPick}
        className="h-9 min-w-0 flex-1 justify-start gap-2 rounded-xl pr-1.5 pl-8 text-left text-[13px] font-normal hover:bg-transparent pointer-coarse:h-auto pointer-coarse:min-h-11"
      >
        <TruncatedText className="min-w-0 flex-1 pointer-coarse:py-1 pointer-coarse:break-all pointer-coarse:whitespace-normal">
          {label}
        </TruncatedText>
        <span className="shrink-0 text-[11px] text-muted-foreground">{suffix}</span>
      </Button>
      {session && (
        <DropdownMenu modal={false} onOpenChange={setMenuOpen}>
          <DropdownMenuTrigger
            disabled={disabled}
            render={
              <Button
                ref={more}
                type="button"
                aria-label={t("agent.more").replace("{name}", () => label)}
                variant="ghost"
                size="icon-xs"
                className="size-7 shrink-0 rounded-full text-muted-foreground hover:bg-foreground/10 hover:text-foreground aria-expanded:bg-foreground/10 aria-expanded:text-foreground pointer-coarse:size-10"
              />
            }
          >
            <Ellipsis aria-hidden />
          </DropdownMenuTrigger>
          <DropdownMenuContent
            side="right"
            align="start"
            sideOffset={6}
            className="w-32 rounded-xl p-1 moonshot:bg-[color-mix(in_srgb,var(--background)_85%,var(--foreground))] moonshot:ring-foreground/15"
            onKeyDown={(e) => e.stopPropagation()}
          >
            <DropdownMenuGroup>
              <DropdownMenuItem
                disabled={menuOpen && !canSubmit(view, { ...selection, action: "rename" })}
                className="h-9 cursor-pointer gap-2 rounded-lg px-2.5 text-[13px] pointer-coarse:h-11"
                onClick={() => setEditing(session.title)}
              >
                <Pencil aria-hidden />
                {t("agent.rename")}
              </DropdownMenuItem>
              <DropdownMenuItem
                variant="destructive"
                disabled={
                  menuOpen && (!path || !canSubmit(view, { ...selection, action: "archive" }))
                }
                className="h-9 cursor-pointer gap-2 rounded-lg px-2.5 text-[13px] pointer-coarse:h-11"
                onClick={() => setDeleting(true)}
              >
                <Trash2 aria-hidden />
                {t("common.delete")}
              </DropdownMenuItem>
            </DropdownMenuGroup>
          </DropdownMenuContent>
        </DropdownMenu>
      )}
      {notice}
      {machine && path && selection.harness && (
        <DeleteConfirmDialog
          open={deleting}
          onOpenChange={setDeleting}
          title={t("agent.delete_title")}
          description={
            t("agent.delete_description").replace(/\{(name|target)\}/g, (_, key) =>
              key === "name"
                ? label
                : [machine.label, harnessNames[selection.harness!], path].join(" · "),
            ) + (selection.harness === "codex" ? t("agent.delete_codex") : "")
          }
          confirmLabel={t("agent.confirm_delete")}
          loading={pending}
          loadingLabel={t("common.deleting")}
          onConfirm={() => void submit("archive")}
        />
      )}
    </div>
  );
}
