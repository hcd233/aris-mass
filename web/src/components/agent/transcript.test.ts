import { describe, expect, it } from "vitest";
import type { AgentEvent, AgentMessage, AgentTaskInput } from "@/lib/types";
import { toMessages } from "./messages";
import { applyEvent, createTranscript, type TranscriptState } from "./transcript";

const directory = { machineId: "m1", harness: "pi", workspaceId: "w1" } as const;
const target = { ...directory, sessionId: "s1" };
const taskId = "r1";
const text = "重连为什么会丢消息？";
const createdAt = "2026-12-23T15:00:00Z";
const send: AgentTaskInput = { ...target, taskId, action: "send", text };
const user = { type: "user", taskId, seq: 2, messageId: "u1", text, createdAt } as const;
const delta = { type: "delta", taskId, seq: 3, messageId: "a1", text: "重连时" } as const;
const events: AgentEvent[] = [
  { type: "history", taskId, seq: 1, messages: [], before: null },
  user,
  delta,
  { ...delta, seq: 4, text: "跳过了离线期间的消息。" },
  { type: "done", taskId, seq: 5, sessionId: "s1" },
];

function replay(...seqs: number[]) {
  return seqs.map((seq) => events[seq - 1]).reduce(applyEvent, createTranscript(send));
}

function native(messageId: string, text = messageId): AgentMessage {
  return { messageId, role: "user", text, createdAt };
}

function history(
  messages: AgentMessage[],
  before: string | null,
  previous?: TranscriptState,
  cursor?: string,
) {
  const taskId = "history-" + messages[0]?.messageId;
  const task: AgentTaskInput = { ...target, taskId, action: "history", before: cursor };
  const page = applyEvent(createTranscript(task, previous), {
    type: "history",
    seq: 1,
    taskId,
    messages,
    before,
  });
  return applyEvent(page, { type: "done", taskId, seq: 2, sessionId: "s1" });
}

describe("agent transcript", () => {
  it("重连跳过已应用事件，原位确认临时提问并拼成完整回复", () => {
    const partial = replay(1, 2, 3);
    const complete = replay(1, 2, 3, 3, 4, 5);
    expect(complete).toEqual(replay(1, 2, 3, 4, 5));
    expect(complete).toMatchObject({ lastAppliedSeq: 5, terminal: true, gap: false });
    expect(applyEvent(complete, { ...delta, seq: 6 })).toBe(complete);
    const [question, answer] = toMessages(complete);
    expect(toMessages(complete)).toHaveLength(2);
    expect(question).toEqual({
      id: toMessages(createTranscript(send))[0].id,
      createdAt,
      modelId: "",
      message: { role: "user", content: text },
    });
    expect(answer).toEqual({
      id: toMessages(partial)[1].id,
      createdAt: "",
      modelId: "",
      message: { role: "assistant", content: "重连时跳过了离线期间的消息。" },
    });
    expect(toMessages(partial)[1].message.content).toBe("重连时");
  });

  it("缺号时不推进或拼接，补齐后才继续", () => {
    const gap = replay(1, 2, 4);
    expect(gap).toMatchObject({ lastAppliedSeq: 2, gap: true, terminal: false });
    expect(toMessages(gap)).toHaveLength(1);
    expect(applyEvent(gap, events[4]).lastAppliedSeq).toBe(2);
    expect(events.slice(2).reduce(applyEvent, gap)).toEqual(replay(1, 2, 3, 4, 5));
  });

  it("忽略其他任务的同名消息，不把 Pi 自动重试接到失败片段上", () => {
    const partial = replay(1, 2, 3);
    expect(applyEvent(partial, { ...delta, taskId: "r2", seq: 4 })).toBe(partial);
    const retry = applyEvent(partial, { ...delta, messageId: "a2", seq: 4, text: "再试" });
    const next = applyEvent(retry, { ...delta, seq: 5, text: "出错" });
    expect(toMessages(next).map((m) => m.message.content)).toEqual([text, "重连时出错", "再试"]);
  });

  it("创建会话时 user 和 bound 可以互换，已绑定目标不能被改写", () => {
    const start = createTranscript({ ...directory, taskId, action: "create", text: "临时稿" });
    const bound = { type: "bound", seq: 1, taskId, sessionId: "s1", title: "会话" } as const;
    const left = applyEvent(applyEvent(start, bound), user);
    const right = applyEvent(applyEvent(start, { ...user, seq: 1 }), { ...bound, seq: 2 });
    expect(left.target).toEqual(target);
    expect(right.target).toEqual(target);
    expect(toMessages(right).map((m) => m.message.content)).toEqual([text]);
    expect(() => applyEvent(right, { ...bound, seq: 3, sessionId: "s2" })).toThrow();
    expect(right.lastAppliedSeq).toBe(2);
    expect(() => applyEvent(start, { ...bound, type: "done" })).toThrow();
    expect(start.lastAppliedSeq).toBe(0);
  });

  it("重开已绑定的 create 时从首条事件重建，不重复显示已落盘的提问", () => {
    const previous = history([native("h1", text)], null);
    const fresh = createTranscript(
      {
        ...target,
        taskId,
        action: "create",
        state: "succeeded",
        lastSeq: 5,
        createdAt,
        updatedAt: createdAt,
      },
      previous,
    );
    expect(fresh.lastAppliedSeq).toBe(0);
    const replayed = applyEvent(
      applyEvent(fresh, {
        type: "bound",
        taskId,
        seq: 1,
        sessionId: "s1",
        title: "创建",
      }),
      user,
    );
    expect(replayed.title).toBe("创建");
    expect(toMessages(replayed).map((m) => m.message.content)).toEqual([text]);
  });

  it("工具按 toolId 更新，仅展示名称和阶段", () => {
    const tool = {
      type: "tool",
      taskId,
      seq: 3,
      toolId: "t1",
      name: "read",
      phase: "started",
      arguments: "secret",
      result: "secret",
    } as const;
    const first = applyEvent(replay(1, 2), tool);
    const second = applyEvent(first, { ...tool, seq: 4, toolId: "t2" });
    const final = applyEvent(second, { ...tool, seq: 5, phase: "failed" });
    expect(final.tools).toEqual(
      new Map([
        ["t1", { name: "read", phase: "failed" }],
        ["t2", { name: "read", phase: "started" }],
      ]),
    );
    expect(toMessages(final)).toHaveLength(1);
  });

  it("EOF 保持未完成，error 终止订阅并保留部分回复", () => {
    const partial = replay(1, 2, 3);
    expect(partial.terminal).toBe(false);
    const failed = applyEvent(partial, { type: "error", taskId, seq: 4, reason: "interrupted" });
    expect(failed).toMatchObject({ terminal: true, reason: "interrupted", lastAppliedSeq: 4 });
    expect(toMessages(failed)[1].message.content).toBe("重连时");
    expect(applyEvent(failed, events[4])).toBe(failed);
  });

  it("生成前按原生 ID 对齐历史并保留更早的分页游标，同文异 ID 不合并", () => {
    const older = history([native("h1", "一样"), native("h2", "一样")], "before-h1");
    const state = applyEvent(createTranscript(send, older), {
      type: "history",
      taskId,
      seq: 1,
      messages: [native("h2", "一样"), native("h3")],
      before: "before-h2",
    });
    expect(state.history.map((m) => m.messageId)).toEqual(["h1", "h2", "h3"]);
    expect(state.before).toBe("before-h1");
    const messages = toMessages(state);
    expect(messages.map((m) => m.message.content)).toEqual(["一样", "一样", "h3", text]);
    expect(messages.slice(0, 2)).toEqual(toMessages(older));
    expect(new Set(messages.map((m) => m.id)).size).toBe(4);
  });

  it("更早页允许相邻或重叠，前插后已有消息定位不变", () => {
    const current = history([native("h3"), native("h4")], "before-h3");
    const older = history([native("h2"), native("h3")], "before-h2", current, "before-h3");
    const oldest = history([native("h1")], null, older, "before-h2");
    expect(oldest.history.map((m) => m.messageId)).toEqual(["h1", "h2", "h3", "h4"]);
    expect(oldest.before).toBeNull();
    expect(toMessages(oldest).slice(2)).toEqual(toMessages(current));
    expect(new Set(toMessages(oldest).map((m) => m.id)).size).toBe(4);
  });

  it("最新历史与旧尾部不连续时舍弃过期窗口，保留新页游标", () => {
    const older = history([native("h1"), native("h2"), native("h3")], "before-h1");
    const fresh = history([native("h2"), native("h4")], "new", older);
    expect(fresh.history.map((m) => m.messageId)).toEqual(["h2", "h4"]);
    expect(fresh.before).toBe("new");
    const other = history([native("z")], null, fresh);
    expect(other.history.map((m) => m.messageId)).toEqual(["z"]);
    expect(other.before).toBeNull();
  });

  it("新窗口重排了旧消息时整页更新，不把旧 ID 再插到前面", () => {
    const previous = history([native("h1"), native("h2")], "before-h1");
    const fresh = history([native("h2"), native("h1")], "new", previous);
    expect(fresh.history.map((m) => m.messageId)).toEqual(["h2", "h1"]);
    expect(fresh.before).toBe("new");
  });

  it("过期翻页游标不能把不同窗口拼在一起", () => {
    const previous = history([native("h3")], "before-h3");
    expect(() => history([native("h1")], null, previous, "before-h2")).toThrow();
    expect(toMessages(previous).map((m) => m.message.content)).toEqual(["h3"]);
  });

  it("前插页与现有窗口乱序交叠时拒绝拼接，保留旧窗口", () => {
    const previous = history([native("h3"), native("h4")], "before-h3");
    expect(() => history([native("h2"), native("h4")], null, previous, "before-h3")).toThrow();
    expect(() => history([native("h4"), native("h3")], null, previous, "before-h3")).toThrow();
    expect(previous.history.map((m) => m.messageId)).toEqual(["h3", "h4"]);
  });

  it("成功的原生整页替换本轮，不拿临时消息 ID 或正文去重", () => {
    const complete = replay(1, 2, 3, 4, 5);
    const fresh = history(
      [
        native("u1", text),
        native("u2", text),
        { ...native("a1", "以落盘为准"), role: "assistant" },
      ],
      null,
      complete,
    );
    expect(toMessages(fresh).map((m) => m.message.content)).toEqual([text, text, "以落盘为准"]);
    expect(toMessages(fresh)[2].createdAt).toBe(createdAt);
    const ids = toMessages(complete).map((m) => m.id);
    expect(toMessages(fresh).every((m) => !ids.includes(m.id))).toBe(true);
    expect(toMessages(complete)[1].message.content).toBe("重连时跳过了离线期间的消息。");
  });

  it("切换目标不沿用其他机器、工具、目录或会话的历史", () => {
    const previous = history([native("h1")], "older");
    for (const change of [
      { machineId: "m2" },
      { harness: "codex" as const },
      { workspaceId: "w2" },
      { sessionId: "s2" },
    ]) {
      const next = createTranscript({ ...send, ...change }, previous);
      expect(next.history).toEqual([]);
      expect(next.before).toBeNull();
      expect(toMessages(next).map((m) => m.message.content)).toEqual([text]);
    }
  });
});
