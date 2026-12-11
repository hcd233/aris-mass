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

type AlertDialogProps = Omit<Extract<GlassDialogProps, { alert: true }>, "alert">;

function AlertDialog(props: AlertDialogProps) {
  return <GlassDialog alert {...props} />;
}

function AlertDialogTrigger(props: React.ComponentProps<typeof GlassDialogTrigger>) {
  return <GlassDialogTrigger {...props} />;
}

function AlertDialogContent({
  className,
  children,
  ...props
}: React.ComponentProps<typeof GlassDialogContent>) {
  return (
    <GlassDialogContent className={className} {...props}>
      <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto">{children}</div>
    </GlassDialogContent>
  );
}

function AlertDialogHeader({ className, ...props }: React.ComponentProps<"div">) {
  return <div className={cn("flex flex-col gap-4", className)} {...props} />;
}

function AlertDialogFooter(props: React.ComponentProps<typeof GlassDialogFooter>) {
  return <GlassDialogFooter {...props} />;
}

function AlertDialogTitle({ className, ...props }: React.ComponentProps<typeof GlassDialogTitle>) {
  return <GlassDialogTitle className={cn("font-heading", className)} {...props} />;
}

function AlertDialogDescription(props: React.ComponentProps<typeof GlassDialogDescription>) {
  return <GlassDialogDescription {...props} />;
}

function AlertDialogAction(props: React.ComponentProps<typeof GlassDialogClose>) {
  return <GlassDialogClose variant="solid" {...props} />;
}

function AlertDialogCancel(props: React.ComponentProps<typeof GlassDialogClose>) {
  return <GlassDialogClose {...props} />;
}

export {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
};
