"use client";

import { useRef, type ReactElement } from "react";
import { ArrowUp, Folder } from "lucide-react";
import { RequestTrace } from "@/components/request-trace";
import { TruncatedText } from "@/components/truncated-text";
import { Button } from "@/components/ui/button";
import {
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupTextarea,
} from "@/components/ui/input-group";
import { useI18n } from "@/lib/i18n";
import { formatRelativeTime } from "@/lib/utils";
import { buildTask, canSend, harnessNames, isSubmitKey, tooLong } from "./actions";
import { canCompose, selectedMachine, targetChanged } from "./catalog";
import { DestinationBar } from "./destination-bar";
import { AgentModelPicker } from "./model-picker";
import { targetKey } from "./selection";
import type { AgentSessionView } from "./use-agent-session";

function TaskNotice({ view }: { view: AgentSessionView }) {
  const { t, locale } = useI18n();
  const { status, reason, selection, catalog, catalogStatus } = view;
  const { machine, harness } = selectedMachine(view.machines, selection);
  const session = catalog?.sessions.find(
    (s) => s.workspaceId === selection.workspaceId && s.sessionId === selection.sessionId,
  );
  const workspace = catalog?.workspaces.find((w) => w.workspaceId === selection.workspaceId);
  let message: string;
  let traceId: string | undefined;
  let action: ReactElement | undefined;
  if (status === "paused" || status === "verifying" || status === "inspect") {
    traceId = view.requestTraceId;
    const inspect = status === "inspect";
    message = t("agent." + status);
    action = (
      <Button
        type="button"
        variant="outline"
        size="xs"
        onClick={inspect ? view.acknowledge : view.reconnect}
      >
        {t(inspect ? "agent.checked" : "agent.reconnect")}
      </Button>
    );
  } else if (status === "reconnecting" || status === "waiting") {
    message = t(status === "waiting" ? "agent.reason_busy" : "agent.reconnecting");
  } else if (status === "queued" && machine) {
    message = t("agent.queued").replace("{name}", () => machine.name);
  } else if (machine && !machine.online) {
    message = t("agent.last_seen").replace(
      "{time}",
      formatRelativeTime(machine.lastSeenAt, locale),
    );
    if (reason) message = t("agent.reason_" + reason) + " " + message;
  } else if (reason) {
    message = t("agent.reason_" + reason);
  } else if (view.modelIssue && catalogStatus === "ready" && !view.busy) {
    message = t("agent." + view.modelIssue);
  } else if (status === "error" || catalogStatus === "error") {
    traceId = catalogStatus === "error" ? view.catalogTraceId : view.requestTraceId;
    message = t(
      catalogStatus === "error" && catalog ? "agent.catalog_stale" : "agent.action_failed",
    );
  } else if (workspace && !workspace.available) {
    message = t("agent.workspace_unavailable");
  } else if (session?.busy) {
    message = t("agent.reason_busy");
  } else if ((status === "readonly" && !canCompose(view)) || status === "offline") {
    message = t("agent.readonly");
  } else if (
    selection.sessionId &&
    !view.busy &&
    (!session?.capabilities?.includes("send") || !harness?.capabilities?.includes("send"))
  ) {
    message = t("agent.reason_unsupported");
  } else {
    return null;
  }
  if (!action && (status === "error" || catalogStatus === "error" || targetChanged(view))) {
    action = (
      <Button type="button" variant="outline" size="xs" onClick={() => void view.refresh()}>
        {t("common.refresh")}
      </Button>
    );
  }
  return (
    <div
      role="status"
      className="flex min-w-0 flex-wrap items-center justify-center gap-2 px-2 pb-2 text-xs break-words text-muted-foreground"
    >
      {message}
      <RequestTrace traceId={traceId} />
      {action}
    </div>
  );
}

export function AgentComposer({ view }: { view: AgentSessionView }): ReactElement {
  const { t } = useI18n();
  const { selection, machines, catalog, draft } = view;
  const { machine } = selectedMachine(machines, selection);
  const path = catalog?.workspaces.find((w) => w.workspaceId === selection.workspaceId)?.path;
  const composing = useRef(false);
  const action = selection.sessionId ? "send" : "create";
  const disabled = !selection.workspaceId || !machine?.online || (!view.busy && !canCompose(view));
  const overLimit = tooLong(draft);
  const sendable = canSend(view);
  const placeholder = !selection.machineId
    ? t("agent.select_device")
    : !machine?.online
      ? t("agent.offline_message")
      : !selection.harness
        ? t("agent.select_harness")
        : !selection.workspaceId
          ? t("agent.select_session")
          : disabled
            ? t("agent.readonly")
            : t("agent.message_to").replace("{harness}", harnessNames[selection.harness]);

  function send() {
    if (composing.current || !sendable) return;
    const input = buildTask(
      selection,
      { action, text: draft },
      crypto.randomUUID(),
      view.modelChoice,
    );
    void view.submit(input).catch(() => {
      // 提交失败、查证和重连状态由当前视图展示。离开旧目标时无须提示。
    });
  }

  return (
    <>
      <TaskNotice view={view} />
      {view.recoverDraft && (
        <div className="flex justify-center pb-2">
          <Button
            type="button"
            variant="outline"
            size="xs"
            disabled={!!draft}
            onClick={view.recoverDraft}
          >
            {t("agent.recover_draft")}
          </Button>
        </div>
      )}
      {view.catalogStatus === "ready" &&
        Array.from(view.rowIssues?.values() ?? [], ({ archive, machineId, harness, traceId }) => {
          if (
            !archive ||
            machineId !== selection.machineId ||
            harness !== selection.harness ||
            (archive.workspaceId === selection.workspaceId &&
              archive.sessionId === selection.sessionId)
          )
            return null;
          const directory = catalog?.workspaces.find((w) => w.workspaceId === archive.workspaceId);
          const target = [
            harnessNames[harness],
            directory?.path ?? archive.workspaceId,
            archive.sessionId,
            archive.taskId,
          ].join(" · ");
          return (
            <div
              key={archive.taskId}
              role="status"
              className="flex min-w-0 flex-wrap items-center justify-center gap-2 px-2 pb-2 text-xs text-muted-foreground"
            >
              <span className="min-w-0 wrap-anywhere">
                {t("agent.inspect_archive")} {target}
                <RequestTrace traceId={traceId} />
              </span>
              <Button
                type="button"
                variant="outline"
                size="xs"
                onClick={archive.acknowledge}
                aria-label={t("agent.checked") + " · " + target}
              >
                {t("agent.checked")}
              </Button>
            </div>
          );
        })}
      {overLimit && (
        <p role="alert" className="pb-2 text-center text-xs text-destructive">
          {t("agent.message_limit")}
        </p>
      )}
      <DestinationBar view={view} />
      <InputGroup className="relative -mt-3 h-auto flex-col items-stretch rounded-[1.5rem] border-border/90 bg-card px-0 pb-0 shadow-xs has-disabled:bg-card has-disabled:opacity-100 dark:bg-card">
        <InputGroupTextarea
          value={draft}
          onChange={(event) => view.setDraft(event.target.value)}
          disabled={disabled}
          autoComplete="off"
          aria-label={t("agent.message")}
          aria-invalid={overLimit}
          placeholder={placeholder}
          className="max-h-40 min-h-12 px-4 pt-3 pb-1 text-[15px] leading-[1.6] pointer-coarse:text-base"
          onCompositionStart={() => {
            composing.current = true;
          }}
          onCompositionEnd={() => {
            composing.current = false;
          }}
          onKeyDown={(event) => {
            if (!composing.current && isSubmitKey(event)) {
              event.preventDefault();
              send();
            }
          }}
        />
        <InputGroupAddon
          align="block-end"
          className="flex-nowrap justify-between gap-1.5 px-3 pb-2"
        >
          <div className="flex min-w-0 flex-1 items-center gap-1.5 pl-1 text-xs text-muted-foreground">
            {path && (
              <>
                <Folder aria-hidden className="size-3.5 shrink-0" />
                <TruncatedText side="top">{path}</TruncatedText>
              </>
            )}
          </div>
          <AgentModelPicker key={targetKey(selection)} view={view} />
          <InputGroupButton
            size="icon-sm"
            variant="default"
            aria-label={t("agent.send")}
            disabled={!sendable}
            className="shrink-0 rounded-full"
            onClick={send}
          >
            <ArrowUp aria-hidden />
          </InputGroupButton>
        </InputGroupAddon>
      </InputGroup>
    </>
  );
}
