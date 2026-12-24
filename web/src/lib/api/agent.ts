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
import { API_BASE, API_PREFIX, ApiError, fetchWithAuth, request } from "./core";

const prefix = `${API_PREFIX}/agent`;
const streamType = "application/x-ndjson";
const actionFields: Record<AgentAction, string[]> = {
  history: ["sessionId", "before"],
  create: ["text", "title"],
  send: ["sessionId", "text"],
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

  getAgentCatalog(query: AgentCatalogQuery, signal: AbortSignal): Promise<AgentCatalogPage> {
    const { machineId, harness, catalogId, part } = query;
    const params = new URLSearchParams({ machineId, harness, catalogId, part: String(part) });
    return request<AgentCatalogPage>(`${prefix}/catalog?${params}`, { signal });
  },

  async submitAgentTask(input: AgentTaskInput, signal: AbortSignal): Promise<AgentTaskSummary> {
    const body = JSON.stringify(input, [
      "taskId",
      "action",
      "machineId",
      "harness",
      "workspaceId",
      ...actionFields[input.action],
    ]);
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
    if (!response.body) throw new ApiError(500, "No response body");
    yield* decodeAgentStream(response.body, id, signal);
  },
};
