export const LOGIN_HANDOFF_KEY = "login.handoff.v1";

type ReadStorage = Pick<Storage, "getItem">;
type WriteStorage = Pick<Storage, "setItem">;
type RemoveStorage = Pick<Storage, "getItem" | "removeItem">;

function defaultStorage(): Storage | null {
  return typeof sessionStorage === "undefined" ? null : sessionStorage;
}

export function isModifiedClick(
  event: Pick<MouseEvent, "button" | "metaKey" | "ctrlKey" | "shiftKey" | "altKey">,
): boolean {
  return event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey;
}

export function cleanAuthUrl(pathname: string, search: string): string {
  const params = new URLSearchParams(search);
  params.delete("code");
  params.delete("state");
  const query = params.toString().replaceAll("+", "%20");
  return query ? `${pathname}?${query}` : pathname;
}

export function hasLoginHandoff(storage: ReadStorage | null = defaultStorage()): boolean {
  if (!storage) return false;
  try {
    return storage.getItem(LOGIN_HANDOFF_KEY) !== null;
  } catch {
    return false;
  }
}

export function markLoginHandoff(storage: WriteStorage | null = defaultStorage()): void {
  if (!storage) return;
  try {
    storage.setItem(LOGIN_HANDOFF_KEY, "1");
  } catch {
    // 存储不可用时静默降级：返回页不播放揭幕，不影响登录。
  }
}

export function consumeLoginHandoff(storage: RemoveStorage | null = defaultStorage()): boolean {
  if (!storage) return false;
  try {
    if (storage.getItem(LOGIN_HANDOFF_KEY) === null) return false;
    storage.removeItem(LOGIN_HANDOFF_KEY);
    return true;
  } catch {
    return false;
  }
}

export type CallbackEntry = "params" | "wait" | "redirect" | "error";

export function resolveCallbackEntry(input: {
  hasParams: boolean;
  isLoading: boolean;
  authenticated: boolean;
}): CallbackEntry {
  if (input.hasParams) return "params";
  if (input.isLoading) return "wait";
  return input.authenticated ? "redirect" : "error";
}

export function shouldAutoRedirectToDashboard(input: {
  completed: boolean;
  accessToken: string | null;
  user: unknown | null;
}): boolean {
  return !input.completed && !!input.accessToken && !!input.user;
}
