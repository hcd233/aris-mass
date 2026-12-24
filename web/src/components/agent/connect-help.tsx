"use client";

import { MonitorSmartphone } from "lucide-react";
import { ArisCliInstall } from "@/app/(dashboard)/upstream/aris-cli-install";
import { CopyButton } from "@/components/ui/copy-button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty";
import { useT } from "@/lib/i18n";

const commands = [
  ["agent.init", "aris init"],
  ["agent.start", "aris agent start"],
  ["agent.status", "aris agent status"],
  ["agent.stop", "aris agent stop"],
];

function ConnectInstructions() {
  const t = useT();
  return (
    <div className="flex w-full min-w-0 flex-col items-start gap-3 text-left">
      <ArisCliInstall />
      <p className="text-sm text-muted-foreground">{t("agent.setup_hint")}</p>
      <dl className="flex w-full flex-col gap-1 rounded-xl bg-muted p-3 text-xs">
        {commands.map(([key, command]) => (
          <div key={key} className="flex flex-wrap items-center justify-between gap-x-2">
            <dt className="text-muted-foreground">{t(key)}</dt>
            <dd className="flex items-center gap-1">
              <code>{command}</code>
              <CopyButton
                variant="icon"
                value={command}
                ariaLabel={t("common.copy") + " " + command}
              />
            </dd>
          </div>
        ))}
      </dl>
    </div>
  );
}

export function ConnectEmpty() {
  const t = useT();
  return (
    <Empty className="mx-auto max-w-md max-sm:px-2">
      <EmptyHeader>
        <MonitorSmartphone aria-hidden />
        <EmptyTitle>{t("agent.connect")}</EmptyTitle>
        <EmptyDescription>{t("agent.permissions")}</EmptyDescription>
      </EmptyHeader>
      <ConnectInstructions />
    </Empty>
  );
}

export function ConnectHelp({
  open,
  onOpenChange,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const t = useT();
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader className="pr-6">
          <DialogTitle>{t("agent.connect")}</DialogTitle>
          <DialogDescription>{t("agent.permissions")}</DialogDescription>
        </DialogHeader>
        <ConnectInstructions />
      </DialogContent>
    </Dialog>
  );
}
