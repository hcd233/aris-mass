export const agentSelectionKey = (userId: number) => `aris.agent.selection.v1.${userId}`;

/** 用户可能在其他页面退出。已挂载的连接页也要同步终止当前读者。 */
export function clearAgentSelection(userId: number) {
  const key = agentSelectionKey(userId);
  try {
    localStorage.removeItem(key);
  } catch {
    // 禁用浏览器存储不应阻止退出。
  }
  window.dispatchEvent(new Event(key));
}
