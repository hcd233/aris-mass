import type { AgentCatalogPage } from "../types";

type Fields = Record<string, unknown>;

export function record(value: unknown): value is Fields {
  return !!value && typeof value === "object" && !Array.isArray(value);
}

export function only(value: object, ...keys: string[]) {
  return Object.keys(value).every((key) => keys.includes(key));
}

export function validID(value: unknown): value is string {
  return typeof value === "string" && value.trim() !== "" && !/[\p{Cc}\p{Cs}]/u.test(value);
}

export function validTime(value: unknown): value is string {
  return (
    typeof value === "string" &&
    /^\d{4}-\d\d-\d\dT/.test(value) &&
    Number.isFinite(Date.parse(value))
  );
}

export function validTitle(value: unknown): value is string {
  return validID(value) && [...value.trim()].length <= 120;
}

export function validModelName(value: unknown) {
  return validTitle(value) && value === value.trim() && !value.includes("://");
}

function token(value: unknown) {
  return typeof value === "string" && /^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$/.test(value);
}

export const selectionFields = ["modelKey", "effort", "followNative"];

// 这里只校验线格式。会话中已下架的选择必须保留，不能按单页目录判定成员关系。
export function validSettings({ modelKey, effort, followNative }: Fields, generation = true) {
  if (modelKey === undefined && effort === undefined && followNative === undefined) return true;
  if (!generation) return false;
  if (followNative !== undefined)
    return followNative === true && modelKey === undefined && effort === undefined;
  return token(modelKey) && (effort === undefined || token(effort));
}

function validModel(value: unknown) {
  if (
    !record(value) ||
    !only(value, "key", "name", "provider", "efforts", "defaultEffort", "isDefault")
  )
    return false;
  const { key, name, provider, efforts, defaultEffort, isDefault } = value;
  return (
    token(key) &&
    validModelName(name) &&
    (provider === undefined || validModelName(provider)) &&
    Array.isArray(efforts) &&
    efforts.every(token) &&
    new Set(efforts).size === efforts.length &&
    (defaultEffort === undefined || efforts.includes(defaultEffort)) &&
    (isDefault === undefined || typeof isDefault === "boolean")
  );
}

function validSession(value: unknown) {
  return (
    record(value) &&
    only(
      value,
      "workspaceId",
      "sessionId",
      "title",
      "updatedAt",
      "busy",
      "capabilities",
      "nativeEffort",
      ...selectionFields,
    ) &&
    validID(value.workspaceId) &&
    validID(value.sessionId) &&
    typeof value.title === "string" &&
    validTime(value.updatedAt) &&
    typeof value.busy === "boolean" &&
    Array.isArray(value.capabilities) &&
    value.capabilities.every((a) => ["history", "send", "rename", "archive"].includes(a)) &&
    (value.nativeEffort === undefined ||
      (value.nativeEffort === true &&
        value.modelKey !== undefined &&
        value.effort === undefined)) &&
    validSettings(value)
  );
}

export function validCatalog(value: unknown): value is AgentCatalogPage {
  if (
    !record(value) ||
    !only(
      value,
      "error",
      "catalogId",
      "part",
      "parts",
      "workspaces",
      "sessions",
      "models",
      "modelSelection",
    )
  )
    return false;
  const {
    catalogId,
    part,
    parts,
    workspaces,
    sessions,
    models = [],
    modelSelection = false,
  } = value;
  return (
    value.error == null &&
    validID(catalogId) &&
    typeof part === "number" &&
    Number.isInteger(part) &&
    part >= 0 &&
    typeof parts === "number" &&
    Number.isInteger(parts) &&
    part < parts &&
    parts <= 128 &&
    Array.isArray(workspaces) &&
    workspaces.every(
      (w) =>
        record(w) &&
        only(w, "workspaceId", "path", "available") &&
        validID(w.workspaceId) &&
        typeof w.path === "string" &&
        typeof w.available === "boolean",
    ) &&
    Array.isArray(sessions) &&
    sessions.every(validSession) &&
    typeof modelSelection === "boolean" &&
    Array.isArray(models) &&
    (modelSelection || !models.length) &&
    models.every(validModel) &&
    new Set(models.map((model) => model.key)).size === models.length
  );
}
