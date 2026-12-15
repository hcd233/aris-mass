"use client";

import { ProviderIcon } from "@/components/provider-icon";
import type { OAuth2Provider } from "@/lib/types";

export function LoginHandoffCover({ provider }: { provider?: OAuth2Provider }) {
  return (
    <div
      data-login-handoff=""
      aria-hidden="true"
      className="fixed inset-0 z-50 grid place-items-center bg-background"
    >
      <div className="flex flex-col items-center gap-3">
        <span className="flex size-12 items-center justify-center rounded-[0.7rem] bg-primary font-display text-2xl font-semibold text-primary-foreground">
          A
        </span>
        {provider && (
          <span className="text-foreground/70">
            <ProviderIcon protocol={provider} size={20} decorative />
          </span>
        )}
      </div>
    </div>
  );
}
