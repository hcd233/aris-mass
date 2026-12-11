"use client";

import type * as React from "react";
import {
  GlassDialog,
  GlassDialogClose,
  GlassDialogContent,
  GlassDialogDescription,
  GlassDialogFooter,
  GlassDialogTitle,
  GlassDialogTrigger,
  type GlassDialogProps,
} from "@/components/liquid-glass/glass-dialog";
import { cn } from "@/lib/utils";

type DialogProps = Extract<GlassDialogProps, { alert?: false }>;

function Dialog(props: DialogProps) {
  return <GlassDialog {...props} />;
}

function DialogTrigger(props: React.ComponentProps<typeof GlassDialogTrigger>) {
  return <GlassDialogTrigger {...props} />;
}

function DialogContent({
  className,
  children,
  ...props
}: React.ComponentProps<typeof GlassDialogContent>) {
  return (
    <GlassDialogContent className={className} {...props}>
      {/* 玻璃面板自身不能是滚动容器（会切掉玻璃边），长内容在它里面滚 */}
      <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto">{children}</div>
    </GlassDialogContent>
  );
}

function DialogHeader({ className, ...props }: React.ComponentProps<"div">) {
  return <div className={cn("flex flex-col gap-4", className)} {...props} />;
}

function DialogFooter(props: React.ComponentProps<typeof GlassDialogFooter>) {
  return <GlassDialogFooter {...props} />;
}

function DialogTitle({ className, ...props }: React.ComponentProps<typeof GlassDialogTitle>) {
  return <GlassDialogTitle className={cn("font-heading", className)} {...props} />;
}

function DialogDescription(props: React.ComponentProps<typeof GlassDialogDescription>) {
  return <GlassDialogDescription {...props} />;
}

function DialogClose(props: React.ComponentProps<typeof GlassDialogClose>) {
  return <GlassDialogClose {...props} />;
}

export {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
};
