const waiters = new Map<string, Set<() => void>>();
const DEFAULT_TIMEOUT_MS = 1500;

export function normalizeRouteKey(href: string): string {
  const [beforeQuery] = href.split("?");
  const [pathname] = beforeQuery.split("#");
  const path = pathname || "/";
  return path.endsWith("/") ? path : `${path}/`;
}

export function waitForRouteCommit(href: string, timeoutMs = DEFAULT_TIMEOUT_MS): Promise<void> {
  const key = normalizeRouteKey(href);
  return new Promise((resolve) => {
    let done = false;
    const settle = () => {
      if (done) return;
      done = true;
      clearTimeout(timer);
      const set = waiters.get(key);
      if (set) {
        set.delete(settle);
        if (set.size === 0) waiters.delete(key);
      }
      resolve();
    };
    let set = waiters.get(key);
    if (!set) waiters.set(key, (set = new Set()));
    set.add(settle);
    const timer = setTimeout(settle, timeoutMs);
  });
}

export function reportRouteCommit(pathname: string): void {
  const key = normalizeRouteKey(pathname);
  const set = waiters.get(key);
  if (!set) return;
  waiters.delete(key);
  for (const settle of [...set]) settle();
}
