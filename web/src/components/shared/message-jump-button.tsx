"use client";

import type { ComponentProps } from "react";
import { ArrowDown } from "lucide-react";
import { useMoonshotGlass } from "@/components/glass/use-moonshot-glass";
import { Button } from "@/components/ui/button";
import { MessageScrollerButton } from "@/components/ui/message-scroller";

function JumpSurface({
  active,
  children,
  ...props
}: ComponentProps<typeof Button> & {
  active: boolean;
}) {
  const glass = useMoonshotGlass(active);
  return (
    <Button {...props} variant="secondary" size="icon-sm" data-glass-host={glass ? "" : undefined}>
      {glass && (
        <glass.GlassLayer material="clear" tint={0.75} blur={6} swell={false} pull={false} />
      )}
      {children}
    </Button>
  );
}

/** 可见性、焦点和滚动行为完全由 MessageScroller 控制。 */
export function MessageJumpButton({
  direction = "end",
  behavior,
  label,
}: Pick<ComponentProps<typeof MessageScrollerButton>, "direction" | "behavior"> & {
  label: string;
}) {
  return (
    <MessageScrollerButton
      direction={direction}
      behavior={behavior}
      className="data-glass-host:rounded-full data-glass-host:focus-visible:outline-2 data-glass-host:focus-visible:outline-offset-2 data-glass-host:focus-visible:outline-foreground"
      render={(props, { active }) => <JumpSurface {...props} active={active} />}
    >
      <ArrowDown />
      <span className="sr-only">{label}</span>
    </MessageScrollerButton>
  );
}
