"use client";

import { createPortal } from "react-dom";
import { ProviderIcon } from "@/components/provider-icon";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog";
import { useT } from "@/lib/i18n";
import type { OAuth2Provider } from "@/lib/types";

export function LoginWindow({
  provider,
  open,
  popup,
  popupBody,
  onCancel,
}: {
  provider: OAuth2Provider;
  popup: boolean;
  open: boolean;
  popupBody?: HTMLElement;
  onCancel: () => void;
}) {
  const t = useT();
  const title = t(provider === "github" ? "auth.login_github" : "auth.login_google");
  const bridge = (
    <div aria-hidden="true" className="flex items-center justify-center gap-3">
      <span className="grid size-12 place-items-center rounded-2xl border bg-background">
        <ProviderIcon protocol={provider} size={24} decorative />
      </span>
      <span className="login-connection h-0.5 w-12 overflow-hidden rounded-full bg-border" />
      <span className="grid size-12 place-items-center rounded-2xl bg-primary font-display text-2xl font-semibold text-primary-foreground">
        A
      </span>
    </div>
  );
  return (
    <>
      {open &&
        popupBody &&
        createPortal(
          <div className="login-window-preview text-center">
            {bridge}
            <p className="mt-5 font-display text-2xl font-semibold">{title}</p>
          </div>,
          popupBody,
        )}
      <Dialog
        open={open}
        onOpenChange={(next) => {
          if (!next) onCancel();
        }}
      >
        <DialogContent className="gap-2 rounded-3xl px-7 py-9 text-center sm:max-w-[22rem]">
          {bridge}
          <DialogTitle className="mt-4 text-2xl font-semibold">{title}</DialogTitle>
          <DialogDescription>
            {t(popup ? "login.popup_wait" : "login.redirecting")}
          </DialogDescription>
        </DialogContent>
      </Dialog>
    </>
  );
}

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
