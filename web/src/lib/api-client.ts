import { authApi } from "./api/auth";
import { demoApi } from "./api/demo";
import { userApi } from "./api/user";
import { sessionApi } from "./api/session";
import { apiKeyApi } from "./api/apikey";
import { upstreamApi } from "./api/upstream";
import { playgroundApi } from "./api/playground";
import { auditApi } from "./api/audit";
import { dashboardApi } from "./api/dashboard";
import { harnessApi } from "./api/harness";
import { triggerApi } from "./api/trigger";
import { cronApi } from "./api/cron";
import { metricsApi } from "./api/metrics";
import { datasetApi } from "./api/dataset";
import { agentApi } from "./api/agent";

export { AUTH_EXPIRED_EVENT, ApiError } from "./api/core";

/**
 * 浏览器端调用后端的唯一入口：请求、鉴权刷新与错误契约在 ./api/core，
 * 各资源的接口按领域拆在 ./api/*，这里合并成一个对象，调用方式统一为 api.xxx()。
 */
export const api = {
  ...authApi,
  ...demoApi,
  ...userApi,
  ...sessionApi,
  ...apiKeyApi,
  ...upstreamApi,
  ...playgroundApi,
  ...auditApi,
  ...dashboardApi,
  ...harnessApi,
  ...triggerApi,
  ...cronApi,
  ...metricsApi,
  ...datasetApi,
  ...agentApi,
};
