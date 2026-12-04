"use client";

import { createContext, useContext, type ReactNode } from "react";
import type { SessionImage } from "@/lib/types";

/** 按 sha256 取图片读取方式；会话详情页与分享页各提供一个。 */
export type SessionImageLoader = (sha256: string) => Promise<SessionImage | undefined>;

const SessionImageContext = createContext<SessionImageLoader | null>(null);

/** 未提供 loader 时图片卡片不可点击。调用方需用 useCallback 稳定引用。 */
export function SessionImageProvider({
  loadImage,
  children,
}: {
  loadImage: SessionImageLoader;
  children: ReactNode;
}) {
  return <SessionImageContext.Provider value={loadImage}>{children}</SessionImageContext.Provider>;
}

export function useSessionImageLoader(): SessionImageLoader | null {
  return useContext(SessionImageContext);
}
