import type {
  AgentModelChoice,
  AgentSelection,
  AgentTaskInput,
  AgentTaskSummary,
} from "@/lib/types";
import { targetKey } from "./selection";

/** 每个页面、账号各自持有草稿。目录草稿、未绑定的创建任务和正式会话互不共用键。 */
export function createSessionDrafts(
  confirmed: (target: AgentSelection, choice: AgentModelChoice) => boolean,
) {
  const drafts = new Map<string, { text: string; from?: string }>();
  const recoverable = new Map<string, string>();
  const choices = new Map<string, AgentModelChoice>();

  function set(selection: AgentSelection, text: string) {
    const key = targetKey(selection);
    recoverable.delete(key);
    if (text) drafts.set(key, { text });
    else drafts.delete(key);
  }

  function move(from: AgentSelection, to: AgentSelection) {
    const source = targetKey(from);
    const destination = targetKey(to);
    if (source === destination) return;
    const draft = drafts.get(source);
    const choice = choices.get(source);
    drafts.delete(source);
    choices.delete(source);
    // 等待 latest 时用户可能已在正式会话输入新内容或另选模型。
    if (draft && !drafts.has(destination))
      drafts.set(destination, { text: draft.text, from: source });
    // 清单可能先于 bound 或 latest 到达，已确认的选择不再作为未发草稿迁移。
    if (choice && !choices.has(destination) && !confirmed(to, choice))
      choices.set(destination, choice);
  }

  function select(selection: AgentSelection, previous?: AgentSelection) {
    if (selection.sessionId && selection.taskId) {
      move({ ...selection, sessionId: null }, selection);
    } else if (previous && !previous.sessionId && !selection.sessionId) {
      // 首次提交或被明确拒绝时，目录草稿和任务草稿之间原位迁移。
      move(previous, selection);
    }
    return drafts.get(targetKey(selection))?.text ?? "";
  }

  function observe(task: AgentTaskSummary) {
    if (task.action === "create" && task.sessionId)
      move({ ...task, sessionId: null }, { ...task, sessionId: task.sessionId });
  }

  function accept(
    input: Extract<AgentTaskInput, { action: "send" | "create" }>,
    sessionId?: string,
  ) {
    let key = targetKey(input.action === "create" ? { ...input, sessionId: null } : input);
    if (input.action === "create" && sessionId) {
      // 已绑定的活动行可能先于查证结果被选中。只清从此任务迁来的原稿，重新输入同文也保留。
      const bound = targetKey({ ...input, sessionId });
      if (drafts.get(bound)?.from === key) key = bound;
    }
    if (drafts.get(key)?.text !== input.text) return;
    drafts.delete(key);
    return key;
  }

  function discard(selection: AgentSelection) {
    const key = targetKey(selection);
    drafts.delete(key);
    recoverable.delete(key);
    choices.delete(key);
  }

  function clear() {
    drafts.clear();
    recoverable.clear();
    choices.clear();
  }

  return { set, select, observe, accept, discard, clear, choices, recoverable };
}
