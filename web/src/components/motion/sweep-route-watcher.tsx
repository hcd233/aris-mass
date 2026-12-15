"use client";

import { useEffect } from "react";
import { usePathname } from "next/navigation";
import { reportRouteCommit } from "@/lib/motion/route-sweep";

export function SweepRouteWatcher() {
  const pathname = usePathname();

  useEffect(() => {
    reportRouteCommit(pathname);
  }, [pathname]);

  return null;
}
