import { isGlassMotionAllowed } from "./tier-store";

type Sweep = typeof import("@/components/liquid-glass/glass-sweep");
let ready: Sweep | null = null;
let loading: Promise<Sweep | null> | undefined;

export async function loadSweep() {
  if (!isGlassMotionAllowed()) return null;
  loading ??= import("@/components/liquid-glass/glass-sweep").catch(() => {
    loading = undefined;
    return null;
  });
  ready = await loading;
  return isGlassMotionAllowed() ? ready : null;
}

// 已预热时同步启动。冷启动只给分块短暂的加载窗口，超时或失败都直接提交业务动作。
export function withSweep(run: (sweep: Sweep | null) => void) {
  if (!isGlassMotionAllowed()) return run(null);
  if (ready) return run(ready);
  let expired = false;
  const timeout = setTimeout(() => {
    expired = true;
    run(null);
  }, 120);
  void loadSweep().then((sweep) => {
    clearTimeout(timeout);
    if (!expired) run(sweep);
  });
}
