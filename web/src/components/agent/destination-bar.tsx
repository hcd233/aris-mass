"use client";

import { useRef, useState, type KeyboardEvent, type ReactElement, type ReactNode } from "react";
import {
  ChevronDown,
  Folder,
  Laptop,
  MessageSquare,
  Monitor,
  PlugZap,
  Plus,
  Search,
  Server,
} from "lucide-react";
import { ProviderIcon } from "@/components/provider-icon";
import { TruncatedText } from "@/components/truncated-text";
import { Button } from "@/components/ui/button";
import { InputGroup, InputGroupAddon, InputGroupInput } from "@/components/ui/input-group";
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from "@/components/ui/popover";
import { useI18n, useT } from "@/lib/i18n";
import type { AgentMachine, AgentSelection } from "@/lib/types";
import { cn, formatInteger, formatRelativeTime } from "@/lib/utils";
import {
  groupSessions,
  machineChoices,
  scopeSelection,
  selectedMachine,
  type CatalogRow,
} from "./catalog";
import { ConnectHelp } from "./connect-help";
import { isGeneration } from "./recovery";
import { targetKey } from "./selection";
import type { AgentSessionView } from "./use-agent-session";

type Level = "device" | "harness" | "session";
const harnessNames = { codex: "Codex", pi: "Pi" };
const widths = {
  device: "max-w-[min(13rem,34%)]",
  harness: "max-w-[min(9rem,24%)]",
  session: "max-w-[min(19rem,40%)]",
};
const menuText =
  "min-w-0 flex-1 pointer-coarse:whitespace-normal pointer-coarse:break-all pointer-coarse:py-1";

function MachineIcon({ machine }: { machine?: AgentMachine }) {
  const Icon = /book|laptop|notebook/i.test(machine?.name ?? "")
    ? Laptop
    : machine?.os === "linux" || /server/i.test(machine?.name ?? "")
      ? Server
      : Monitor;
  return <Icon aria-hidden className="size-4 shrink-0" />;
}

function move(event: KeyboardEvent<HTMLDivElement>) {
  const { currentTarget, target, key } = event;
  if (
    event.defaultPrevented ||
    event.nativeEvent.isComposing ||
    !currentTarget.contains(target as Node)
  )
    return;
  const searching = target instanceof HTMLInputElement && target.hasAttribute("data-choice-search");
  if (!searching && !(target instanceof HTMLButtonElement && target.hasAttribute("data-choice")))
    return;
  const choices = Array.from(
    currentTarget.querySelectorAll<HTMLButtonElement>(
      'button[data-choice]:enabled:not([aria-disabled="true"])',
    ),
  );
  if (key === "Enter" && searching) {
    event.preventDefault();
    choices[0]?.click();
    return;
  }
  if (!choices.length || (key !== "ArrowDown" && key !== "ArrowUp")) return;
  event.preventDefault();
  const i = choices.indexOf(target as HTMLButtonElement);
  const next = key === "ArrowDown" ? (i + 1) % choices.length : i <= 0 ? choices.length - 1 : i - 1;
  choices[next].focus();
}

function Picker({
  level,
  label,
  icon,
  disabled,
  open,
  onOpenChange,
  children,
}: {
  level: Level;
  label?: string;
  icon?: ReactNode;
  disabled?: boolean;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  children: (query: string) => ReactNode;
}) {
  const t = useT();
  const [query, setQuery] = useState("");
  const scroll = useRef(0);
  const title = t("agent.select_" + level);
  const hint = t("agent.search_" + level);
  return (
    <Popover open={!disabled && open} onOpenChange={onOpenChange}>
      <PopoverTrigger
        type="button"
        disabled={disabled}
        data-level={level}
        aria-label={label ? title + " · " + label : title}
        className={cn(
          "flex h-8 min-w-0 items-center gap-1.5 rounded-full px-2 text-[13px] text-foreground/80 outline-hidden hover:bg-foreground/5 focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-default disabled:text-muted-foreground disabled:opacity-50 disabled:hover:bg-transparent data-popup-open:bg-foreground/10 data-popup-open:text-foreground max-sm:h-9 max-sm:gap-1 max-sm:px-1.5 max-sm:text-xs [&>svg]:shrink-0",
          widths[level],
        )}
      >
        {icon}
        <TruncatedText className="min-w-0 text-left" side="bottom">
          {label || title}
        </TruncatedText>
        <ChevronDown
          aria-hidden
          className="size-3 shrink-0 text-muted-foreground max-[420px]:hidden"
        />
      </PopoverTrigger>
      <PopoverContent
        positionMethod="fixed"
        side="top"
        sideOffset={7}
        align="start"
        collisionPadding={12}
        data-panel={level}
        onKeyDown={move}
        initialFocus={(kind) => kind !== "touch" && !window.matchMedia("(pointer: coarse)").matches}
        finalFocus={(kind) => kind === "keyboard"}
        className={cn(
          "max-h-[min(27rem,var(--available-height))] max-w-[calc(100vw-1.5rem)] gap-0 overflow-hidden rounded-[18px] p-1.5 shadow-lg moonshot:bg-[color-mix(in_srgb,var(--background)_88%,var(--foreground))] moonshot:ring-foreground/15",
          level === "session" ? "w-[22rem]" : "w-[17rem]",
        )}
      >
        <PopoverTitle className="sr-only">{title}</PopoverTitle>
        <InputGroup className="mb-1 h-9 shrink-0 rounded-none border-0 border-b border-border/80! bg-transparent! px-0 shadow-none ring-0!">
          <InputGroupAddon className="pl-2.5">
            <Search aria-hidden />
          </InputGroupAddon>
          <InputGroupInput
            data-choice-search=""
            type="search"
            aria-label={hint}
            placeholder={hint}
            autoComplete="off"
            className="h-9 text-[13px] pointer-coarse:text-base"
            value={query}
            onChange={(event) => {
              scroll.current = 0;
              setQuery(event.target.value);
            }}
          />
        </InputGroup>
        <div
          ref={(node) => {
            if (node) node.scrollTop = scroll.current;
          }}
          onScroll={(event) => {
            scroll.current = event.currentTarget.scrollTop;
          }}
          className="min-h-0 overflow-y-auto overscroll-contain"
        >
          {children(query.trim().toLowerCase())}
        </div>
      </PopoverContent>
    </Popover>
  );
}

function Choice({
  label,
  icon,
  suffix,
  active,
  disabled,
  onPick,
}: {
  label: string;
  icon?: ReactNode;
  suffix: ReactNode;
  active: boolean;
  disabled?: boolean;
  onPick: () => void;
}) {
  return (
    <Button
      type="button"
      variant="ghost"
      data-choice=""
      disabled={disabled}
      aria-current={active || undefined}
      onClick={onPick}
      className={cn(
        "h-9 w-full min-w-0 justify-start gap-2.5 rounded-xl px-2.5 text-left text-[13px] font-normal disabled:text-muted-foreground disabled:opacity-45 disabled:grayscale pointer-coarse:h-auto pointer-coarse:min-h-11",
        active && "bg-muted text-foreground hover:bg-muted moonshot:bg-foreground/10",
        !icon && "pl-8",
      )}
    >
      {icon}
      <TruncatedText className={menuText}>{label}</TruncatedText>
      <span className="flex shrink-0 items-center gap-1.5 text-[11px] text-muted-foreground">
        {suffix}
      </span>
    </Button>
  );
}

function Notice({ children, retry }: { children: ReactNode; retry?: () => void }) {
  const t = useT();
  return (
    <div
      role="status"
      className="flex flex-wrap items-center justify-center gap-1 px-2 py-3 text-center text-xs text-muted-foreground"
    >
      {children}
      {retry && (
        <Button type="button" size="xs" variant="ghost" onClick={retry}>
          {t("common.retry")}
        </Button>
      )}
    </div>
  );
}

function SessionRow({
  row,
  active,
  onPick,
}: {
  row: CatalogRow;
  active: boolean;
  onPick: () => void;
}) {
  const { t, locale } = useI18n();
  const { selection, session, task, title } = row;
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
  return <Choice label={label} active={active} suffix={suffix} onPick={onPick} />;
}

function SessionList({
  view,
  query,
  pick,
}: {
  view: AgentSessionView;
  query: string;
  pick: (next: AgentSelection) => void;
}) {
  const t = useT();
  const { selection, catalog, catalogStatus } = view;
  const { harness } = selectedMachine(view.machines, selection);
  const groups = groupSessions(view, query);
  const stale = catalogStatus === "error" || harness?.status !== "ready";
  return (
    <>
      {stale ? (
        <Notice retry={() => void view.refresh()}>
          {t(catalog ? "agent.catalog_stale" : "agent.catalog_error")}
        </Notice>
      ) : catalogStatus !== "ready" ? (
        <Notice>{t("common.loading")}</Notice>
      ) : (
        !groups.length && (
          <Notice retry={query ? undefined : () => void view.refresh()}>
            {t(query ? "agent.no_match" : "agent.no_workspace")}
          </Notice>
        )
      )}
      {groups.map(({ workspaceId, workspace, label, rows, canCreate }) => (
        <div
          key={workspaceId}
          className="mt-1 border-t border-border/70 pt-1 first:mt-0 first:border-none first:pt-0"
        >
          <div className="flex min-h-9 min-w-0 items-center gap-2 pr-1 pl-2.5 text-xs text-muted-foreground">
            <Folder aria-hidden className="size-3.5 shrink-0" />
            <TruncatedText
              className="min-w-0 flex-1 font-medium pointer-coarse:hidden"
              tooltip={workspace?.path}
            >
              {label}
            </TruncatedText>
            <span className="hidden min-w-0 flex-1 py-1 font-medium break-all pointer-coarse:block">
              {workspace?.path ?? label}
            </span>
            {canCreate && (
              <Button
                type="button"
                size="xs"
                variant="ghost"
                className="min-w-0 gap-1 rounded-full px-1.5 text-[11px] font-normal pointer-coarse:h-11"
                aria-label={t("agent.create_in").replace("{path}", () => workspace?.path ?? label)}
                aria-current={
                  (selection.workspaceId === workspaceId &&
                    !selection.sessionId &&
                    !selection.taskId) ||
                  undefined
                }
                onClick={() => pick({ ...selection, workspaceId, sessionId: null, taskId: null })}
              >
                <Plus data-icon="inline-start" aria-hidden />
                {t("agent.new")}
              </Button>
            )}
          </div>
          {!workspace?.available && (
            <p className="px-8 pb-1 text-xs text-muted-foreground">
              {t("agent.workspace_unavailable")}
            </p>
          )}
          {rows.map((row) => (
            <SessionRow
              key={targetKey(row.selection)}
              row={row}
              active={
                targetKey(row.selection) === targetKey(selection) ||
                (!!selection.taskId && row.selection.taskId === selection.taskId)
              }
              onPick={() => pick(row.selection)}
            />
          ))}
          {!rows.length && (
            <p className="px-8 pb-2 text-xs text-muted-foreground">{t("agent.no_session")}</p>
          )}
        </div>
      ))}
    </>
  );
}

export function DestinationBar({ view }: { view: AgentSessionView }): ReactElement {
  const t = useT();
  const [menu, setMenu] = useState<Level | null>(null);
  const [help, setHelp] = useState(false);
  const { machines, selection, catalog } = view;
  const { machine, harness } = selectedMachine(machines, selection);
  const disabled = {
    device: false,
    harness: !machine?.online,
    session: !machine?.online || !harness,
  };
  // 设备掉线时丢弃已打开的下级菜单，恢复在线后等待再次手动展开。
  if (menu && disabled[menu]) setMenu(null);
  const choices = machineChoices(machines);
  const current = choices.find((c) => c.machine === machine);
  const session = catalog?.sessions.find(
    (s) => s.workspaceId === selection.workspaceId && s.sessionId === selection.sessionId,
  );
  const title = selection.sessionId
    ? session?.title || view.transcript?.title || t("agent.untitled")
    : selection.taskId
      ? t(view.transcript?.terminal ? "agent.creation_failed" : "agent.creating")
      : selection.workspaceId
        ? t("agent.new_session")
        : undefined;
  function pick(next: AgentSelection | null) {
    if (!next) return;
    setMenu(null);
    if (selection.taskId && next.taskId === selection.taskId) return;
    if (targetKey(next) !== targetKey(selection)) view.select(next);
  }
  function picker(level: Level) {
    return {
      level,
      open: menu === level,
      disabled: disabled[level],
      onOpenChange: (open: boolean) =>
        setMenu((previous) => (open ? level : previous === level ? null : previous)),
    };
  }
  function connect() {
    setMenu(null);
    setHelp(true);
  }
  return (
    <div
      role="group"
      aria-label={t("agent.switch")}
      className="mx-2 flex min-w-0 items-center gap-0.5 rounded-t-[20px] bg-secondary px-2 pt-1.5 pb-4 max-sm:mx-1 max-sm:gap-0 max-sm:px-1 dark:bg-muted"
    >
      <Picker
        {...picker("device")}
        label={current?.label}
        icon={
          <span className="relative shrink-0">
            <MachineIcon machine={machine} />
            {machine && (
              <span
                aria-hidden
                className={cn(
                  "absolute -right-0.5 bottom-0 size-1.5 rounded-full ring-1 ring-secondary",
                  machine.online ? "bg-positive" : "bg-muted-foreground",
                )}
              />
            )}
          </span>
        }
      >
        {(query) => {
          const devices = query ? machineChoices(machines, query) : choices;
          return (
            <>
              {!devices.length &&
                (!machines.length && view.catalogStatus === "error" ? (
                  <Notice retry={() => void view.refresh()}>{t("agent.devices_error")}</Notice>
                ) : (
                  <Notice>
                    {t(
                      query
                        ? "agent.no_match"
                        : view.status === "loading"
                          ? "common.loading"
                          : "agent.no_device",
                    )}
                  </Notice>
                ))}
              {devices.map(({ machine: m, label }) => (
                <Choice
                  key={m.machineId}
                  label={label}
                  active={m.machineId === selection.machineId}
                  disabled={!m.online}
                  icon={<MachineIcon machine={m} />}
                  onPick={() => pick(scopeSelection(selection, m))}
                  suffix={
                    <>
                      <span
                        aria-hidden
                        className={cn(
                          "size-1.5 shrink-0 rounded-full",
                          m.online ? "bg-positive" : "bg-muted-foreground/50",
                        )}
                      />
                      {t(m.online ? "agent.online" : "agent.offline")}
                    </>
                  }
                />
              ))}
              <div className="mt-1 border-t border-border/70 pt-1">
                <Button
                  type="button"
                  variant="ghost"
                  className="h-9 w-full justify-start gap-2.5 rounded-xl px-2.5 text-[13px] font-normal text-muted-foreground pointer-coarse:h-11"
                  onClick={connect}
                >
                  <PlugZap data-icon="inline-start" aria-hidden />
                  {t("agent.connect")}
                </Button>
              </div>
            </>
          );
        }}
      </Picker>
      <Picker
        {...picker("harness")}
        key={selection.machineId}
        label={selection.harness ? harnessNames[selection.harness] : undefined}
        icon={
          selection.harness && <ProviderIcon protocol={selection.harness} size={15} decorative />
        }
      >
        {(query) => {
          const tools = machine?.harnesses.filter((h) => h.harness.includes(query)) ?? [];
          if (!machine || !tools.length)
            return query ? (
              <Notice>{t("agent.no_match")}</Notice>
            ) : (
              <>
                <Notice retry={() => void view.refresh()}>{t("agent.no_harness")}</Notice>
                <Button type="button" variant="ghost" className="w-full" onClick={connect}>
                  {t("agent.connect")}
                </Button>
              </>
            );
          return tools.map((tool) => (
            <Choice
              key={tool.harness}
              label={harnessNames[tool.harness]}
              active={tool.harness === selection.harness}
              icon={<ProviderIcon protocol={tool.harness} size={16} decorative />}
              onPick={() => pick(scopeSelection(selection, machine, tool.harness))}
              suffix={
                tool.status === "ready"
                  ? t("agent.sessions").replace("{count}", formatInteger(tool.sessionCount))
                  : t("agent." + tool.status)
              }
            />
          ));
        }}
      </Picker>
      <Picker
        {...picker("session")}
        key={JSON.stringify([selection.machineId, selection.harness])}
        label={title}
        icon={<MessageSquare aria-hidden className="size-3.5 shrink-0" />}
      >
        {(query) => <SessionList view={view} query={query} pick={pick} />}
      </Picker>
      <ConnectHelp open={help} onOpenChange={setHelp} />
    </div>
  );
}
