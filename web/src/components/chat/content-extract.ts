import type { MessageItem } from "@/lib/types";

export interface ContentPart {
  type?: string;
  text?: string;
  image_url?: string | { url?: string; detail?: string };
  input_audio?: { data?: string; format?: string };
  file?: { filename?: string; file_id?: string; file_data?: string };
  refusal?: string;
  audio_data?: string;
  audio_format?: string;
  file_data?: string;
  file_id?: string;
  filename?: string;
  image_detail?: string;
  /** 引用形态（aris-blob:sha256:）的图片元数据 */
  image_mime?: string;
  image_size?: number;
}

export interface ExtractedContent {
  text: string;
  parts: ContentPart[];
}

export function extractContent(content: unknown): ExtractedContent {
  if (!content) return { text: "", parts: [] };
  if (typeof content === "string") return { text: content, parts: [] };
  if (!Array.isArray(content)) return { text: "", parts: [] };

  const textBuf: string[] = [];
  const parts: ContentPart[] = [];
  for (const raw of content as Record<string, unknown>[]) {
    const part = raw as ContentPart;
    if (part.type === "text" && typeof part.text === "string") {
      textBuf.push(part.text);
    } else {
      parts.push(part);
    }
  }
  return { text: textBuf.join("\n"), parts };
}

export function imageURLOf(part: ContentPart): string | undefined {
  if (typeof part.image_url === "string") return part.image_url;
  if (part.image_url && typeof part.image_url === "object") {
    return part.image_url.url;
  }
  return undefined;
}

function normalizeToolCallID(id: string): string {
  return id.replace(/[_-]/g, "").toLowerCase();
}

// 消息窗口变化时会重建结果表，旧窗口的别名索引随表一起回收。
const aliases = new WeakMap<Record<string, ToolResultInfo>, Map<string, string | null>>();

function indexAliases(map: Record<string, ToolResultInfo>, ids: Iterable<string>) {
  const index = new Map<string, string | null>();
  for (const id of ids) {
    const alias = normalizeToolCallID(id);
    index.set(alias, index.has(alias) ? null : id);
  }
  aliases.set(map, index);
  return index;
}

export function lookupToolResult(
  map: Record<string, ToolResultInfo>,
  id: string,
): ToolResultInfo | undefined {
  if (Object.hasOwn(map, id)) return map[id];
  const index = aliases.get(map) ?? indexAliases(map, Object.keys(map));
  const key = index.get(normalizeToolCallID(id));
  return key ? map[key] : undefined;
}

export interface ToolResultInfo {
  text: string;
  rawContent?: string;
  /** 工具结果中的非文本部分（如截图） */
  parts?: ContentPart[];
}

export function buildToolResultsByID(messages: MessageItem[]): Record<string, ToolResultInfo> {
  const map: Record<string, ToolResultInfo> = Object.create(null);
  const ids = new Set<string>();
  for (const m of messages) {
    const id = m.message.tool_call_id;
    if (!id) continue;
    if (m.message.role !== "tool" && m.message.role !== "user") continue;
    const { text, parts } = extractContent(m.message.content);
    const result = {
      text,
      rawContent: m.message.raw_content,
      parts: parts.length ? parts : undefined,
    };
    if (!ids.has(id)) {
      ids.add(id);
      map[id] = result;
      continue;
    }
    // 同一 ID 的不同输出无法区分轮次；保留冲突标记，避免回落到其他调用的别名。
    const previous = map[id];
    if (
      previous &&
      (previous.text !== text ||
        previous.rawContent !== result.rawContent ||
        JSON.stringify(previous.parts) !== JSON.stringify(result.parts))
    )
      delete map[id];
  }
  const index = indexAliases(map, ids);
  // 回执只有一条也可能对应多个调用。此时只允许精确 ID，不借用同别名的结果。
  const called = new Set<string>();
  for (const { message } of messages) {
    for (const call of message.tool_calls ?? []) {
      if (!call.id) continue;
      const alias = normalizeToolCallID(call.id);
      if (called.has(alias)) index.set(alias, null);
      called.add(alias);
    }
  }
  return map;
}
