"use client";

import Link from "next/link";
import { useLayoutEffect, useRef } from "react";
import { ArrowRight, ArrowUpRight } from "lucide-react";
import { useMoonshotGlass } from "@/components/glass/use-moonshot-glass";
import { ProviderIcon } from "@/components/provider-icon";
import { Button } from "@/components/ui/button";
import { useT } from "@/lib/i18n";
import { GITHUB_REPO_URL, type PortalCtaLabelKey } from "@/lib/portal";
import { cn } from "@/lib/utils";

export function PortalActions({
  cta,
  closing = false,
}: {
  cta: { href: string; labelKey: PortalCtaLabelKey };
  closing?: boolean;
}) {
  const t = useT();
  const glass = useMoonshotGlass();
  const primary = useRef<HTMLAnchorElement>(null);

  useLayoutEffect(() => {
    // 画布卸载后引擎无法找到原链接，切换主题或动效档位时清除悬停缩放。
    if (!glass) primary.current?.style.removeProperty("scale");
  }, [glass]);

  return (
    <div
      className={cn("flex flex-wrap gap-3", closing ? "mt-2" : "mt-9 items-center justify-center")}
    >
      <Button
        size="lg"
        className="rounded-full"
        nativeButton={false}
        render={<Link ref={primary} href={cta.href} />}
        data-glass-host={glass ? "" : undefined}
      >
        {glass && <glass.GlassLayer material="tinted" pull={false} />}
        {t(cta.labelKey)}
        <ArrowRight data-icon="inline-end" />
      </Button>
      <Button
        size="lg"
        variant="outline"
        className={cn("rounded-full", closing && "bg-transparent")}
        nativeButton={false}
        render={<a href={GITHUB_REPO_URL} target="_blank" rel="noopener noreferrer" />}
      >
        <ProviderIcon decorative protocol="github" size={16} />
        {t("portal.cta.github")}
        <ArrowUpRight data-icon="inline-end" />
      </Button>
    </div>
  );
}
