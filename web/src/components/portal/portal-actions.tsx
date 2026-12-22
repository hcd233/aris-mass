"use client";

import Link from "next/link";
import { ArrowUpRight } from "lucide-react";
import { useGlassButton } from "@/components/glass/use-glass-button";
import { ProviderIcon } from "@/components/provider-icon";
import { Button } from "@/components/ui/button";
import { useT } from "@/lib/i18n";
import { useSweepLink } from "@/lib/motion/use-sweep-link";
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
  const { glass, ref: primary } = useGlassButton<HTMLAnchorElement>();
  const onCtaClick = useSweepLink(cta.href);

  return (
    <div
      className={cn(
        "grid w-full max-w-72 gap-3 md:w-fit md:max-w-none md:grid-cols-2",
        closing ? "mt-2 max-md:mx-auto" : "mt-8",
      )}
    >
      <Button
        size="lg"
        className="h-12 w-full rounded-full px-3 text-sm md:w-64"
        nativeButton={false}
        render={
          <Link
            ref={primary}
            href={cta.href}
            onClick={onCtaClick}
            draggable={glass ? false : undefined}
          />
        }
        data-glass-host={glass ? "" : undefined}
      >
        {glass && <glass.GlassLayer material="tinted" />}
        {t(cta.labelKey)}
      </Button>
      <Button
        size="lg"
        variant="outline"
        className={cn("h-12 w-full rounded-full px-3 text-sm md:w-64", closing && "bg-transparent")}
        nativeButton={false}
        render={<a href={GITHUB_REPO_URL} target="_blank" rel="noopener noreferrer" />}
      >
        <span className="inline-flex items-center gap-2">
          <ProviderIcon decorative protocol="github" size={16} />
          {t("portal.cta.github")}
          <ArrowUpRight aria-hidden="true" className="size-3.5" />
        </span>
      </Button>
    </div>
  );
}
