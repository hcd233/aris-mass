import { API_BASE, API_PREFIX, ApiError, fetchWithAuth } from "./core";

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
    if (!res.body) throw new ApiError(500, "No response body");

    const reader = res.body.getReader();
    const decoder = new TextDecoder();
    let buffer = "";
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      const lines = buffer.split("\n");
      buffer = lines.pop() ?? "";
      for (const line of lines) {
        if (line.trim()) onLine(line);
      }
    }
    if (buffer.trim()) onLine(buffer);
  },
};
