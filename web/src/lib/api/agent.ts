import type {
  AgentAction,
  AgentCatalogPage,
  AgentCatalogQuery,
  AgentEvent,
  AgentMachine,
  AgentMachineListRsp,
  AgentTarget,
  AgentTaskInput,
  AgentTaskRsp,
  AgentTaskSummary,
} from "../types";
import { decodeAgentStream } from "./agent-stream";
import { selectionFields, validCatalog, validSettings } from "./agent-wire";
import {
  API_BASE,
  API_PREFIX,
  ApiError,
  fetchWithAuth,
  request,
  isAbortError,
  responseTraceId,
} from "./core";

const prefix = `${API_PREFIX}/agent`;
const streamType = "application/x-ndjson";
const actionFields: Record<AgentAction, string[]> = {
  history: ["sessionId", "before"],
  create: ["text", "title", ...selectionFields],
  send: ["sessionId", "text", ...selectionFields],
  rename: ["sessionId", "title"],
  archive: ["sessionId"],
};

function requireTask({ task }: AgentTaskRsp, id: string): AgentTaskSummary {
  if (!task || task.taskId !== id) throw new Error("Invalid agent task response");
  return task;
}

export const agentApi = {
  async listAgentMachines(signal: AbortSignal): Promise<AgentMachine[]> {
    const { machines } = await request<AgentMachineListRsp>(`${prefix}/machine/list`, { signal });
    if (!Array.isArray(machines)) throw new Error("Invalid agent machine list");
    return machines;
  },

  async getAgentCatalog(query: AgentCatalogQuery, signal: AbortSignal): Promise<AgentCatalogPage> {
    const { machineId, harness, catalogId, part } = query;
    const params = new URLSearchParams({ machineId, harness, catalogId, part: String(part) });
    const page = await request<unknown>(`${prefix}/catalog?${params}`, { signal });
    if (!validCatalog(page)) throw new Error("Invalid agent catalog");
    return page;
  },

  async submitAgentTask(input: AgentTaskInput, signal: AbortSignal): Promise<AgentTaskSummary> {
    const generation = input.action === "create" || input.action === "send";
    if (!validSettings(input, generation)) throw new Error("Invalid agent model settings");
    const fields = [
      "taskId",
      "action",
      "machineId",
      "harness",
      "workspaceId",
      ...actionFields[input.action],
    ];
    const payload = Object.fromEntries(
      Object.entries(input).filter(([key]) => fields.includes(key)),
    );
    if (
      Object.entries(payload).some(
        ([key, value]) =>
          key !== "followNative" && value !== undefined && typeof value !== "string",
      )
    ) {
      throw new Error("Invalid agent task field");
    }
    const body = JSON.stringify(payload);
    const result = await request<AgentTaskRsp>(`${prefix}/task`, { method: "POST", body, signal });
    return requireTask(result, input.taskId);
  },

  async getAgentTask(id: string, signal: AbortSignal): Promise<AgentTaskSummary> {
    const params = new URLSearchParams({ id });
    const result = await request<AgentTaskRsp>(`${prefix}/task?${params}`, { signal });
    return requireTask(result, id);
  },

  async getLatestAgentTask(
    target: AgentTarget,
    signal: AbortSignal,
  ): Promise<AgentTaskSummary | null> {
    const { machineId, harness, workspaceId, sessionId } = target;
    const params = new URLSearchParams({ machineId, harness, workspaceId, sessionId });
    const { task } = await request<AgentTaskRsp>(`${prefix}/task/latest?${params}`, { signal });
    if (task === null) return null;
    if (
      typeof task?.taskId !== "string" ||
      !task.taskId.trim() ||
      (task.action !== "create" && task.action !== "send") ||
      task.machineId !== machineId ||
      task.harness !== harness ||
      task.workspaceId !== workspaceId ||
      task.sessionId !== sessionId
    ) {
      throw new Error("Invalid agent task target");
    }
    return task;
  },

  async *streamAgentTask(
    id: string,
    after: number,
    signal: AbortSignal,
    onOpen?: (traceId?: string) => void,
  ): AsyncIterable<AgentEvent> {
    const params = new URLSearchParams({ id, after: String(after) });
    const response = await fetchWithAuth(
      (headers) =>
        fetch(`${API_BASE}${prefix}/task/stream?${params}`, {
          headers: { ...headers, Accept: streamType },
          signal,
        }),
      streamType,
    );
    const traceId = responseTraceId(response);
    if (!response.body) throw new ApiError(500, "", traceId);
    onOpen?.(traceId);
    try {
      yield* decodeAgentStream(response.body, id, signal);
    } catch (err) {
      signal.throwIfAborted();
      if (!traceId || isAbortError(err)) throw err;
      throw new ApiError(response.status, "", traceId);
    }
  },
};
