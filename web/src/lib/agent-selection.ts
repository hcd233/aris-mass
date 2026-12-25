export const agentSelectionKey = (userId: number) => `aris.agent.selection.v1.${userId}`;

export const agentPendingPrefix = (userId: number) => `aris.agent.pending.v1.${userId}.`;

export function agentPendingKeys(userId: number) {
  const prefix = agentPendingPrefix(userId);
  const keys: string[] = [];
  for (let i = 0; i < localStorage.length; i++) {
    const key = localStorage.key(i);
    if (key?.startsWith(prefix)) keys.push(key);
  }
  return keys;
}

/** 用户可能在其他页面退出。已挂载的连接页也要同步终止当前读者。 */
export function clearAgentSelection(userId: number) {
  const key = agentSelectionKey(userId);
  try {
    localStorage.removeItem(key);
    for (const pending of agentPendingKeys(userId)) localStorage.removeItem(pending);
  } catch {
    // 禁用浏览器存储不应阻止退出。
  }
  window.dispatchEvent(new Event(key));
}
