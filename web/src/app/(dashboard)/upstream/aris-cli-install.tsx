"use client";

import { useState } from "react";
import { Terminal } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  CodeBlock,
  CodeBlockActions,
  CodeBlockContent,
  CodeBlockCopyButton,
  CodeBlockHeader,
} from "@/components/ui/code-block";
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from "@/components/ui/popover";
import { API_BASE } from "@/lib/api/core";
import { useT } from "@/lib/i18n";

export function ArisCliInstall() {
  const t = useT();
  const [command, setCommand] = useState("");

  const handleOpenChange = (open: boolean) => {
    if (!open) return;
    const base = new URL(API_BASE, window.location.origin);
    const url = new URL("/install.sh", base);
    // URL 中允许单引号，复制给 shell 前按 POSIX sh 规则转义。
    setCommand(`curl -fsSL '${url.href.replaceAll("'", "'\\''")}' | sh`);
  };

  return (
    <Popover glass="grow" onOpenChange={handleOpenChange}>
      <PopoverTrigger render={<Button variant="outline" />}>
        <Terminal data-icon="inline-start" aria-hidden="true" />
        {t("upstream.install_cli")}
      </PopoverTrigger>
      <PopoverContent align="end" className="w-[min(28rem,calc(100vw-1.5rem))]">
        <CodeBlock size="sm">
          <CodeBlockHeader>
            <PopoverTitle>{t("upstream.install_cli")}</PopoverTitle>
            <CodeBlockActions>
              <CodeBlockCopyButton value={command} ariaLabel={t("upstream.copy_install_command")} />
            </CodeBlockActions>
          </CodeBlockHeader>
          <CodeBlockContent wrap>{command}</CodeBlockContent>
        </CodeBlock>
      </PopoverContent>
    </Popover>
  );
}
