"use client";

import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type SetStateAction,
} from "react";
import { showErrorToast } from "@/lib/api-error-handler";
import { isAbortError } from "@/lib/api/core";
import { clampPage } from "@/lib/pagination";
import type { PageInfo } from "@/lib/types";
import { useRequestSeq } from "@/hooks/use-request-seq";

/** 一页数据：业务错误由 api-client 抛出 ApiError，`extra` 携带列表之外的附加字段。 */
export interface PageResult<T, X = undefined> {
  items?: T[];
  pageInfo?: PageInfo;
  extra?: X;
}

export interface UsePaginatedListOptions<T, Q, X> {
  fetchPage: (
    page: number,
    pageSize: number,
    query: Q,
    signal: AbortSignal,
  ) => Promise<PageResult<T, X>>;
  /** 页码与页大小持久化到 localStorage 的 `${persistKey}.page` / `.pageSize`；不传则不持久化 */
  persistKey?: string;
  /** 请求发起时即保存目标页，与已持久化的筛选、排序同步。默认只保存成功页。 */
  persistOnRequest?: boolean;
  /** 加载失败 toast 标题；不传则静默失败 */
  errorTitle?: string;
  defaultPageSize?: number;
}

export type SetListItems<T> = (update: SetStateAction<T[]>, phase?: "pending" | "settled") => void;

export interface LoadOptions {
  /** 不切换 loading（后台刷新时保持表格不闪骨架） */
  silent?: boolean;
}

/**
 * 分页列表数据层：页码持久化 + 请求取消（切换筛选/翻页时中止上一轮）+ 竞态守卫 + 错误 toast + loading。
 *
 * 查询条件由调用方经 `load(page, pageSize, query)` 显式传入，不读闭包里的 state——
 * 切换排序/时间范围时 setState 尚未生效，必须把新值直接带进请求。
 * 页码或每页条数传 undefined 时沿用目标值（含在途请求及越界回页）。
 * `reload` 复用最近的查询条件，取消或卸载后不再发请求。
 * `load` 和 `reload` 引用稳定，返回本次结果，过期或失败时返回 undefined。
 */
export function usePaginatedList<T, Q = void, X = undefined>(
  options: UsePaginatedListOptions<T, Q, X>,
) {
  const { persistKey, defaultPageSize = 20 } = options;
  const pageKey = persistKey && `${persistKey}.page`;
  const pageSizeKey = persistKey && `${persistKey}.pageSize`;

  const [items, setRows] = useState<T[]>([]);
  const [pageInfo, setPageInfo] = useState<PageInfo>(() => ({
    page: readStored(pageKey, 1),
    pageSize: readStored(pageSizeKey, defaultPageSize),
    total: 0,
  }));
  const [loading, setLoading] = useState(true);
  const [failed, setFailed] = useState(false);

  const optionsRef = useRef(options);
  useLayoutEffect(() => {
    optionsRef.current = options;
  });
  const requestSeq = useRequestSeq();
  const active = useRef<{
    controller: AbortController;
    query: Q;
    edits?: Array<(rows: T[]) => T[]>;
  } | null>(null);
  const target = useRef<Pick<PageInfo, "page" | "pageSize">>(pageInfo);

  // 乐观更新是单飞的。静默刷新既要保留先前尚未确认的操作，也要合并读取期间的行更新。
  const pendingEdit = useRef<((rows: T[]) => T[]) | null>(null);
  const setItems = useCallback<SetListItems<T>>((update, phase) => {
    if (typeof update === "function") {
      if (phase) pendingEdit.current = phase === "pending" ? update : null;
      active.current?.edits?.push(update);
    }
    setRows(update);
  }, []);

  // 切换到其他视图时组件仍挂载。即使请求忽略 abort，也不能回写数据或提示错误。
  const cancel = useCallback(() => {
    requestSeq.begin();
    active.current?.controller.abort();
    active.current = null;
    setLoading(false);
  }, [requestSeq]);

  useEffect(() => cancel, [cancel]);

  const load = useCallback(
    async (
      page: number | undefined,
      pageSize: number | undefined,
      query: Q,
      { silent = false }: LoadOptions = {},
    ): Promise<PageResult<T, X> | undefined> => {
      const { fetchPage, errorTitle, persistKey: key, persistOnRequest } = optionsRef.current;
      const setTarget = (next: Pick<PageInfo, "page" | "pageSize">, save = persistOnRequest) => {
        target.current = next;
        if (save) {
          writeStored(key && `${key}.page`, next.page);
          writeStored(key && `${key}.pageSize`, next.pageSize);
        }
      };
      const seq = requestSeq.begin();
      // 上一轮请求直接中止：只丢结果不取消会让连点时请求堆积、后端压力不降。
      active.current?.controller.abort();
      const controller = new AbortController();
      const edits: Array<(rows: T[]) => T[]> | undefined = silent ? [] : undefined;
      if (pendingEdit.current) edits?.push(pendingEdit.current);
      active.current = { controller, query, edits };
      page ??= target.current.page;
      pageSize ??= target.current.pageSize;
      setTarget({ page, pageSize });
      setFailed(false);
      if (!silent) setLoading(true);
      try {
        let rsp = await fetchPage(page, pageSize, query, controller.signal);
        if (!requestSeq.isCurrent(seq)) return undefined;

        // 页码来自 localStorage，数据被删或他人删除后可能超过总页数。
        // 不钳制会永远停在空页（分页条仍显示旧页码），这里按服务端 total 重取末页。
        const total = Number(rsp.pageInfo?.total ?? 0);
        const size = rsp.pageInfo?.pageSize ?? pageSize;
        const targetPage = clampPage(rsp.pageInfo?.page ?? page, total, size);
        if (rsp.pageInfo && targetPage !== rsp.pageInfo.page) {
          setTarget({ page: targetPage, pageSize: size });
          const clamped = await fetchPage(targetPage, size, query, controller.signal);
          if (!requestSeq.isCurrent(seq)) return undefined;
          rsp = clamped;
        }

        if (edits?.length) {
          rsp = { ...rsp, items: edits.reduce((rows, edit) => edit(rows), rsp.items ?? []) };
        }
        setRows(rsp.items ?? []);
        if (rsp.pageInfo) {
          setTarget(rsp.pageInfo, true);
          setPageInfo(rsp.pageInfo);
        }
        return rsp;
      } catch (err) {
        if (isAbortError(err)) return undefined;
        if (requestSeq.isCurrent(seq)) {
          setFailed(true);
          if (errorTitle !== undefined) showErrorToast(err, { title: errorTitle });
        }
        return undefined;
      } finally {
        if (requestSeq.isCurrent(seq)) {
          if (active.current) active.current.edits = undefined;
          setLoading(false);
        }
      }
    },
    [requestSeq],
  );

  const reload = useCallback(
    async (page?: number, pageSize?: number, options?: LoadOptions) => {
      if (active.current) return load(page, pageSize, active.current.query, options);
    },
    [load],
  );

  return { items, setItems, pageInfo, loading, failed, load, reload, cancel };
}

function readStored(key: string | undefined, fallback: number): number {
  if (!key || typeof window === "undefined") return fallback;
  try {
    const v: unknown = JSON.parse(localStorage.getItem(key) ?? "null");
    return typeof v === "number" ? v : fallback;
  } catch {
    return fallback;
  }
}

function writeStored(key: string | undefined, value: number): void {
  if (!key) return;
  try {
    localStorage.setItem(key, JSON.stringify(value));
  } catch {
    // storage quota exceeded, ignore silently
  }
}
