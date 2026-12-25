import { act, Children, isValidElement, type ComponentProps, type ReactNode } from "react";
import { createRoot, type Root } from "react-dom/client";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "@/lib/api-client";
import { ApiError } from "@/lib/api/core";
import { Item } from "@/components/ui/item";
import { TableRow } from "@/components/ui/table";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { TimeRangePicker } from "@/components/ui/time-range-picker";
import { DeleteConfirmDialog } from "@/components/delete-confirm-dialog";
import { DeleteIconButton } from "@/components/delete-button";
import { PaginationBar } from "@/components/pagination-bar";
import { ListEmptyState } from "@/components/list-empty-state";
import { TruncatedText } from "@/components/truncated-text";
import { TableSkeleton } from "@/components/table-skeleton";
import { ScoreDots } from "@/components/session-detail/score-dots";
import { useIsMobile } from "@/hooks/use-mobile";
import type { ListSessionsRsp } from "@/lib/types";
import SessionsPage from "../page";

let tree: ReactNode;
vi.mock("@/components/permission-guard", () => ({
  PermissionGuard: ({ children }: { children: ReactNode }) => {
    tree = children;
    return null;
  },
}));
vi.mock("next/navigation", () => ({ useRouter: () => ({ push: vi.fn() }) }));
vi.mock("@/lib/api-client", () => ({
  api: {
    listSessions: vi.fn(),
    batchDeleteSessions: vi.fn(),
    deleteSession: vi.fn(),
    scoreSession: vi.fn(),
  },
}));
vi.mock("@/lib/auth-context", () => ({
  useAuth: () => ({ isDemo: () => false, isAdmin: () => false }),
}));
vi.mock("@/lib/i18n", () => ({
  translate: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key, locale: "en" }),
  useT: () => (key: string) => key,
}));
vi.mock("@/hooks/use-mobile", () => ({ useIsMobile: vi.fn() }));
vi.mock("@/components/provider-icon", () => ({ ProviderIcon: () => null }));
vi.mock("@/components/share/share-dialog", () => ({ ShareDialog: () => null }));

// 权限组件截取页面输出；空容器只承载 React 调度，不需要额外安装 DOM 模拟器。
let root: Root;
beforeEach(() => {
  vi.resetAllMocks();
  vi.mocked(api.deleteSession).mockResolvedValue({ error: null, deletedCount: 1 });
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal("window", { HTMLIFrameElement: class {} });
  const container = Object.assign(new EventTarget(), {
    nodeType: 1,
    tagName: "DIV",
    ownerDocument: Object.assign(new EventTarget(), { defaultView: window }),
  });
  root = createRoot(container as unknown as Element);
});
afterEach(async () => {
  await act(() => root.unmount());
  vi.unstubAllGlobals();
});
const mount = () => act(() => root.render(<SessionsPage />));

function* elements(
  node: ReactNode,
): Generator<React.ReactElement<{ children?: ReactNode; action?: ReactNode }>> {
  for (const child of Children.toArray(node)) {
    if (!isValidElement<{ children?: ReactNode; action?: ReactNode }>(child)) continue;
    yield child;
    yield* elements(child.props.children);
    yield* elements(child.props.action);
  }
}
function matches<C extends React.ElementType>(type: C) {
  return [...elements(tree)]
    .filter((el) => el.type === type)
    .map((el) => el as React.ReactElement<ComponentProps<C>>);
}
function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: Error) => void;
  const promise = new Promise<T>((yes, no) => {
    resolve = yes;
    reject = no;
  });
  return { promise, resolve, reject };
}
function response(ids: number[], page = 1): ListSessionsRsp {
  return {
    error: null,
    sessions: ids.map((id) => ({
      id,
      summary: `Session ${id}`,
      createdAt: "",
      updatedAt: "",
      messageCount: 0,
      toolCount: 0,
    })),
    pageInfo: { page, pageSize: 20, total: ids.length ? 60 : 0 },
  };
}
const list = vi.mocked(api.listSessions);
const batchDialog = () =>
  matches(DeleteConfirmDialog).find((el) => el.props.title === "sessions.batch_delete_title")!
    .props;
const rowCheckbox = () =>
  matches(Checkbox).find((el) => el.props["aria-label"] === "sessions.select_aria")!.props;
const retry = () => matches(Button).find((el) => el.props.children === "common.retry");
const openSingle = (index = 0) =>
  act(() => {
    matches(DeleteIconButton)[index].props.onClick?.({ stopPropagation() {} } as never);
  });
const selectRow = () =>
  act(() => {
    rowCheckbox().onCheckedChange?.(true, {} as never);
  });
const openBulk = () =>
  act(() => {
    matches(Button)
      .find((el) => el.props.variant === "destructive")!
      .props.onClick?.({} as never);
  });
const switchRange = () =>
  act(() => {
    matches(TimeRangePicker)[0].props.onChange("7d", "", "");
  });

describe("session list interactions", () => {
  it.each([false, true])("offers a focusable summary detail link (mobile: %s)", async (mobile) => {
    vi.mocked(useIsMobile).mockReturnValue(mobile);
    list.mockResolvedValue(response([7]));
    await mount();
    const row = mobile ? matches(Item)[0] : matches(TableRow).at(-1)!;
    const markup = renderToStaticMarkup(row);
    expect(markup).toMatch(/<a\b[^>]*href="[^"]*\/sessions\/detail\/?\?id=7"[^>]*>Session 7<\/a>/);
  });

  it("closes pending bulk confirmation and forgets selection when the time range changes", async () => {
    list.mockResolvedValueOnce(response([7])).mockResolvedValueOnce(response([8]));
    await mount();
    await selectRow();
    await openBulk();
    expect(batchDialog().open).toBe(true);
    await switchRange();
    expect(batchDialog().open).toBe(false);
    expect(matches(Button).some((el) => el.props.variant === "destructive")).toBe(false);
    await act(() => batchDialog().onConfirm());
    expect(api.batchDeleteSessions).not.toHaveBeenCalled();
  });

  it("separates loading, load failure and empty success, and retries the requested page", async () => {
    list.mockResolvedValueOnce(response([7]));
    await mount();
    const pending = deferred<ListSessionsRsp>();
    list.mockReturnValueOnce(pending.promise);
    await act(() => {
      matches(PaginationBar)[0].props.onChange(2, 20);
    });
    expect(matches(TableSkeleton)).toHaveLength(1);
    await act(() => pending.reject(new Error("offline")));
    expect(matches(TruncatedText)).toHaveLength(0);
    expect(matches(ListEmptyState).some((el) => el.props.message === "sessions.no_sessions")).toBe(
      false,
    );
    expect(retry()).toBeDefined();
    list.mockResolvedValueOnce(response([]));
    await act(() => {
      retry()!.props.onClick?.({} as never);
    });
    expect(list.mock.lastCall?.[0].page).toBe(2);
    expect(matches(ListEmptyState)[0].props.message).toBe("sessions.no_sessions");
  });

  it("删除后的静默刷新保留其他行刚保存的评分", async () => {
    const refresh = deferred<ListSessionsRsp>();
    list.mockResolvedValueOnce(response([7, 8])).mockReturnValueOnce(refresh.promise);
    await mount();
    await openSingle();
    await act(() => matches(DeleteConfirmDialog)[0].props.onConfirm());
    await act(async () => matches(ScoreDots)[1].props.onScore(4));
    expect(matches(ScoreDots)[1].props.score).toBe(4);
    await act(() => refresh.resolve(response([8])));
    expect(matches(ScoreDots).map((el) => el.props.score)).toEqual([4]);
  });

  it("keeps same-query rows and offers a retry when a background refresh fails", async () => {
    list.mockResolvedValueOnce(response([7, 8])).mockRejectedValueOnce(new Error("offline"));
    await mount();
    await openSingle();
    await act(() => matches(DeleteConfirmDialog)[0].props.onConfirm());
    expect(matches(TruncatedText).some((el) => el.props.children === "Session 8")).toBe(true);
    expect(matches(TableSkeleton)).toHaveLength(0);
    expect(retry()).toBeDefined();
  });

  it.each(["single", "bulk"])(
    "refreshes the clamped page after a second %s deletion finishes",
    async (kind) => {
      const firstRefresh = deferred<ListSessionsRsp>();
      const secondRefresh = deferred<ListSessionsRsp>();
      const secondDeletion = deferred<Awaited<ReturnType<typeof api.deleteSession>>>();
      list
        .mockResolvedValueOnce(response([1]))
        .mockResolvedValueOnce(response([7, 8], 3))
        .mockReturnValueOnce(firstRefresh.promise)
        .mockResolvedValueOnce({
          ...response([8, 9], 2),
          pageInfo: { page: 2, pageSize: 20, total: 22 },
        })
        .mockReturnValueOnce(secondRefresh.promise);
      await mount();
      await act(() => {
        matches(PaginationBar)[0].props.onChange(3, 20);
      });
      await openSingle();
      await act(() => matches(DeleteConfirmDialog)[0].props.onConfirm());

      if (kind === "single") {
        vi.mocked(api.deleteSession).mockReturnValueOnce(secondDeletion.promise);
        await openSingle(1);
        await act(() => {
          void matches(DeleteConfirmDialog)[0].props.onConfirm();
        });
      } else {
        vi.mocked(api.batchDeleteSessions).mockReturnValueOnce(secondDeletion.promise);
        await act(() => {
          matches(Checkbox)
            .at(-1)!
            .props.onCheckedChange?.(true, {} as never);
        });
        await openBulk();
        await act(() => {
          void batchDialog().onConfirm();
        });
      }
      await act(() =>
        firstRefresh.resolve({
          ...response([], 3),
          pageInfo: { page: 3, pageSize: 20, total: 22 },
        }),
      );
      expect(matches(TruncatedText).map((el) => el.props.children)).toEqual([
        "Session 8",
        "Session 9",
      ]);
      await act(async () => {
        secondDeletion.resolve({ error: null, deletedCount: 1 });
        await secondDeletion.promise;
      });
      expect(matches(TableSkeleton)).toHaveLength(0);
      await act(async () => {
        secondRefresh.resolve({
          ...response([9], 2),
          pageInfo: { page: 2, pageSize: 20, total: 21 },
        });
        await secondRefresh.promise;
      });
      expect(matches(TruncatedText).map((el) => el.props.children)).toEqual(["Session 9"]);
      expect(list.mock.calls.map(([params]) => params.page)).toEqual([1, 3, 3, 2, 2]);
    },
  );

  it("does not reload obsolete conditions after an earlier deletion finishes", async () => {
    const deletion = deferred<Awaited<ReturnType<typeof api.deleteSession>>>();
    vi.mocked(api.deleteSession).mockReturnValueOnce(deletion.promise);
    list
      .mockResolvedValueOnce(response([7]))
      .mockResolvedValueOnce(response([8]))
      .mockResolvedValueOnce(response([7]));
    await mount();
    await openSingle();
    await act(() => {
      void matches(DeleteConfirmDialog)[0].props.onConfirm();
    });
    await switchRange();
    await act(() => deletion.resolve({ error: null, deletedCount: 1 }));
    expect(matches(TruncatedText).map((el) => el.props.children)).toEqual(["Session 8"]);
  });

  it("never restores an obsolete result or failure after the latest query succeeds", async () => {
    const first = deferred<ListSessionsRsp>();
    list.mockReturnValueOnce(first.promise).mockResolvedValueOnce(response([8]));
    await mount();
    expect(matches(TableSkeleton)).toHaveLength(1);
    await switchRange();
    await act(() => first.reject(new Error("late")));
    expect(retry()).toBeUndefined();
    expect(matches(TruncatedText).map((el) => el.props.children)).toEqual(["Session 8"]);
  });

  it("cannot confirm a single deletion from a previous time range", async () => {
    list.mockResolvedValueOnce(response([7])).mockResolvedValueOnce(response([8]));
    await mount();
    await openSingle();
    expect(matches(DeleteConfirmDialog)[0].props.open).toBe(true);
    await switchRange();
    expect(matches(DeleteConfirmDialog)[0].props.open).toBe(false);
    await act(() => matches(DeleteConfirmDialog)[0].props.onConfirm());
    expect(api.deleteSession).not.toHaveBeenCalled();
  });

  it("does not re-open a bulk confirmation after a refresh removes its last selected row", async () => {
    const refresh = deferred<ListSessionsRsp>();
    list.mockResolvedValueOnce(response([7, 8])).mockReturnValueOnce(refresh.promise);
    await mount();
    await openSingle();
    await act(() => matches(DeleteConfirmDialog)[0].props.onConfirm());
    await selectRow();
    await openBulk();
    expect(batchDialog().open).toBe(true);
    await act(() => refresh.resolve(response([8])));
    expect(batchDialog().open).toBe(false);
    await selectRow();
    expect(batchDialog().open).toBe(false);
  });

  it("does not report a business error as a successful empty list", async () => {
    list.mockRejectedValueOnce(
      new ApiError(200, JSON.stringify({ error: { code: 10000, message: "failed" } })),
    );
    await mount();
    expect(retry()).toBeDefined();
  });

  it("stops the clear-rating click before it reaches the row", () => {
    const clear = vi.fn();
    const event = { stopPropagation: vi.fn() };
    function Probe() {
      tree = ScoreDots({ score: 3, scoring: false, onScore: vi.fn(), onClear: clear });
      return null;
    }
    renderToStaticMarkup(<Probe />);
    matches("button")
      .find((el) => el.props["aria-label"] === "score_dots.remove")!
      .props.onClick?.(event as never);
    expect(clear).toHaveBeenCalledOnce();
    expect(event.stopPropagation).toHaveBeenCalledOnce();
  });
});
