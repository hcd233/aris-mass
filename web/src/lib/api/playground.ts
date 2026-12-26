import {
  API_BASE,
  API_PREFIX,
  ApiError,
  fetchWithAuth,
  isAbortError,
  responseTraceId,
} from "./core";

export const playgroundApi = {
  /** Playground 流式调试调用：逐 SSE 行回调（"data: ..." 原行），返回最终响应状态 */
  async playgroundChatStream(
    apiKeyID: number,
    body: Record<string, unknown>,
    onLine: (line: string) => void,
    signal?: AbortSignal,
  ): Promise<void> {
    const res = await fetchWithAuth(
      (headers) =>
        fetch(`${API_BASE}${API_PREFIX}/playground/chat?apiKeyID=${apiKeyID}`, {
          method: "POST",
          headers,
          body: JSON.stringify({ ...body, stream: true }),
          signal,
        }),
      "text/event-stream",
    );
    const traceId = responseTraceId(res);
    if (!res.body) throw new ApiError(500, "", traceId);

    const reader = res.body.getReader();
    const decoder = new TextDecoder();
    let buffer = "";
    let finished = false;
    const deliver = (line: string) => {
      if (!line.trim()) return;
      if (/^data:\s*\[DONE\]\s*$/.test(line.trim())) finished = true;
      onLine(line);
    };
    for (;;) {
      const { done, value } = await reader.read().catch((err) => {
        signal?.throwIfAborted();
        if (!traceId || isAbortError(err)) throw err;
        throw new ApiError(res.status, "", traceId);
      });
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      const lines = buffer.split("\n");
      buffer = lines.pop() ?? "";
      for (const line of lines) deliver(line);
    }
    deliver(buffer);
    signal?.throwIfAborted();
    // 网关读取上游失败时可能写入错误帧后正常关闭 HTTP，不能只检查 EOF。
    if (!finished) throw new ApiError(res.status, "", traceId);
  },
};
