import { createContext, useContext, useLayoutEffect } from "react";
import type { AgentSessionView } from "./use-agent-session";

export const LiveReading = createContext<AgentSessionView["holdLiveMessage"] | null>(null);

// 仅随实际展开的面板挂载。面板收起或离开当前消息时释放，不依赖点击方式。
export function LiveDetail({ messageId }: { messageId: number }) {
  const hold = useContext(LiveReading);
  useLayoutEffect(() => hold?.(messageId), [hold, messageId]);
  return null;
}
