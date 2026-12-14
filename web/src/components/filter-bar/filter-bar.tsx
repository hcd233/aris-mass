"use client";

import { useEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import { Combobox as ComboboxPrimitive } from "@base-ui/react";
import { Search, X } from "lucide-react";
import { cn } from "@/lib/utils";
import { useT } from "@/lib/i18n";
import { useGlassMotion } from "@/lib/motion/tier-store";
import {
  GlassPopupAnchor,
  GlassPopupSurface,
  useGlassPopup,
} from "@/components/liquid-glass/glass-popup";
import { finishExit } from "@/components/glass/popup";
import { GlassSelect } from "@/components/liquid-glass/glass-select";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Combobox,
  ComboboxContent,
  ComboboxEmpty,
  ComboboxItem,
  ComboboxList,
  useComboboxAnchor,
} from "@/components/ui/combobox";
import { Spinner } from "@/components/ui/spinner";
import type { FilterToken } from "./filter-dsl";
import { useOptionSearch } from "./use-option-search";
import type { FacetDef } from "./types";
import type { UseFilterBarReturn } from "./use-filter-bar";
import { TruncatedText } from "@/components/truncated-text";

export interface FilterBarProps extends Pick<
  UseFilterBarReturn,
  "tokens" | "addToken" | "removeToken" | "clearTokens" | "loadOptions" | "loadingKey"
> {
  facets: FacetDef[];
  placeholder?: string;
  className?: string;
}

type SuggestionRow =
  | { kind: "facet"; facet: FacetDef }
  | { kind: "value"; facet: FacetDef; value: string; label?: string }
  | { kind: "more" | "retry" }
  | { kind: "keyword"; text: string };

const COLON_RE = /[:：]/;

/** Select 写入的完整 key 优先，手输时也支持 key 或 label 的前缀。 */
function matchDraftFacet(input: string, facets: FacetDef[]) {
  const match = input.match(COLON_RE);
  if (!match || match.index === undefined || match.index === 0) return null;
  const prefix = input.slice(0, match.index);
  const facet =
    facets.find((f) => !f.hidden && f.key === prefix) ??
    facets.find((f) => !f.hidden && (f.key.startsWith(prefix) || f.label.startsWith(prefix)));
  if (!facet) return null;
  return { facet, valueQuery: input.slice(match.index + 1) };
}

function rowKey(row: SuggestionRow) {
  if (row.kind === "facet") return `f:${row.facet.key}`;
  if (row.kind === "value") return `v:${row.facet.key}:${row.value}`;
  return row.kind === "keyword" ? `kw:${row.text}` : row.kind;
}

/**
 * 筛选条：已选条件以标签形式内联在输入框前，建议弹层由 shadcn Combobox 承载
 * （弹层 Portal 到 body、键盘高亮与选中、点击外部收起都交给 Base UI）。
 *
 * 两步选择：GlassSelect 选维度，或直接键入前缀；输入变为 `key:` 后选值生成标签。
 * 维度选择保持普通样式，值建议弹层在玻璃可用时以液态玻璃呈现。
 * 无匹配 facet 的输入作为关键词标签。Combobox 的 value 恒为 null，只把「选中事件」
 * 当作动作；输入框文本完全受控，只接受用户键入引起的变化。
 */
export function FilterBar({
  facets,
  tokens,
  addToken,
  removeToken,
  clearTokens,
  loadOptions,
  loadingKey,
  placeholder,
  className,
}: FilterBarProps) {
  const t = useT();
  const fields = useMemo(
    () => facets.filter((f) => !f.hidden).map(({ key, label }) => ({ value: key, label })),
    [facets],
  );
  const effects = useGlassMotion();
  const glassPopup = useGlassPopup({ tempo: "quick" });
  const anchorRef = useComboboxAnchor();
  const inputRef = useRef<HTMLInputElement>(null);
  const highlighted = useRef<SuggestionRow | undefined>(undefined);
  const [input, setInput] = useState("");
  const [open, setOpen] = useState(false);
  const [valueOptions, setValueOptions] = useState<string[]>([]);
  const [glassShell, setGlassShell] = useState(false);

  const draft = matchDraftFacet(input, facets);
  const draftKey = draft?.facet.key ?? null;
  const remote = useOptionSearch(
    open ? draft?.facet.searchOptions : undefined,
    draft?.valueQuery.trim() ?? "",
  );

  // 值编辑态变化时解析该 facet 的选项（静态直接给，异步经 loadOptions 缓存）
  /* eslint-disable react-hooks/set-state-in-effect -- 值建议选项随 draft facet 切换而解析，与 sessions 页 options 加载同模式 */
  useEffect(() => {
    if (!draft || draft.facet.searchOptions) {
      setValueOptions([]);
      return;
    }
    let cancelled = false;
    void loadOptions(draft.facet).then((items) => {
      if (!cancelled) setValueOptions(items);
    });
    return () => {
      cancelled = true;
    };
    /* eslint-disable-next-line react-hooks/exhaustive-deps -- 仅 draft facet 切换驱动；loadOptions 引用稳定 */
  }, [draftKey]);
  /* eslint-enable react-hooks/set-state-in-effect */

  const { heading, rows } = useMemo((): { heading: string; rows: SuggestionRow[] } => {
    if (draft) {
      const heading = t("filter_bar.suggest_values").replace("{facet}", draft.facet.label);
      if (draft.facet.searchOptions) {
        const rows: SuggestionRow[] = remote.items
          .filter((o) => !tokens.some((tk) => tk.key === draft.facet.key && tk.value === o.value))
          .map((o) => ({ kind: "value", facet: draft.facet, ...o }));
        if (!remote.loading && (remote.failed || remote.hasMore))
          rows.push({ kind: remote.failed ? "retry" : "more" });
        return { heading, rows };
      }
      const q = draft.valueQuery.toLowerCase();
      const candidates = valueOptions
        .filter((v) => !q || v.toLowerCase().includes(q))
        .filter((v) => !tokens.some((tk) => tk.key === draft.facet.key && tk.value === v));
      return {
        heading,
        rows: candidates.map((v) => ({ kind: "value", facet: draft.facet, value: v })),
      };
    }
    const q = input.trim().toLowerCase();
    if (!q) return { heading: "", rows: [] };
    const matched = facets.filter(
      (f) => !f.hidden && (f.key.toLowerCase().includes(q) || f.label.includes(input.trim())),
    );
    if (matched.length === 0) {
      return { heading: t("filter_bar.keyword"), rows: [{ kind: "keyword", text: input.trim() }] };
    }
    return {
      heading: t("filter_bar.suggest_facets"),
      rows: matched.map((f) => ({ kind: "facet", facet: f })),
    };
  }, [draft, valueOptions, tokens, facets, input, t, remote]);

  const loading = draft?.facet.searchOptions ? remote.loading : loadingKey !== null && !!draft;
  const popupOpen = open && (rows.length > 0 || loading || !!draft);
  // 值建议弹层打开期间保留玻璃外壳到退场动画结束；切回维度/关键词建议时立即撤下。
  if (effects && draft && popupOpen && !glassShell) setGlassShell(true);
  if (glassShell && (!effects || (popupOpen && !draft))) setGlassShell(false);
  const glassOn = effects && glassShell;

  const pick = (row: SuggestionRow) => {
    if (row.kind === "more" || row.kind === "retry") {
      remote.advance();
    } else if (row.kind === "facet") {
      setInput(`${row.facet.key}:`);
    } else if (row.kind === "value") {
      addToken({
        key: row.facet.key,
        value: row.value,
        ...(row.label ? { label: row.label } : {}),
      });
      setInput("");
    } else if (row.kind === "keyword") {
      addToken({ key: null, value: row.text });
      setInput("");
    }
    setOpen(true);
    inputRef.current?.focus();
  };

  // 方向键 / Enter（选中高亮项）/ Esc 由 Base UI 处理；这里只补筛选条特有的按键
  const onKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Tab" && open && highlighted.current) {
      e.preventDefault();
      pick(highlighted.current);
      return;
    }
    if (e.key === "Enter" && !draft && rows.length === 0 && input.trim()) {
      e.preventDefault();
      pick({ kind: "keyword", text: input.trim() });
      return;
    }
    if (e.key === "Backspace" && !input && tokens.length > 0) {
      removeToken(tokens.length - 1);
    }
  };

  const tokenLabel = (tk: FilterToken) => {
    if (tk.key === null) return { k: t("filter_bar.keyword"), v: `“${tk.value}”`, free: true };
    const facet = facets.find((f) => f.key === tk.key);
    return {
      k: facet?.label ?? tk.key,
      v: tk.label ?? facet?.formatValue?.(tk.value) ?? tk.value,
      free: false,
    };
  };

  const rowText = (row: SuggestionRow) => {
    if (row.kind === "facet") return row.facet.label;
    if (row.kind === "value") return row.label ?? row.facet.formatValue?.(row.value) ?? row.value;
    if (row.kind === "keyword") return t("filter_bar.keyword_hint").replace("{text}", row.text);
    return t(row.kind === "more" ? "filter_bar.load_more" : "common.retry");
  };

  return (
    <Combobox<SuggestionRow>
      items={rows}
      filter={null}
      value={null}
      onValueChange={(row) => {
        if (row) pick(row);
      }}
      inputValue={input}
      onInputValueChange={(value, details) => {
        // 选中、失焦等引起的回填/清空一律忽略：输入框只反映用户键入
        if (details.reason !== "input-change") return;
        setInput(value);
        setOpen(true);
      }}
      open={popupOpen}
      onOpenChange={(next, details) => {
        // 选中前缀或翻页后保持值建议打开。
        if (!next && details.reason === "item-press") return;
        setOpen(next);
      }}
      onOpenChangeComplete={(next) => {
        if (!next) setGlassShell(false);
      }}
      onItemHighlighted={(row) => {
        highlighted.current = row ?? undefined;
      }}
      itemToStringLabel={rowText}
      autoHighlight
    >
      <div
        className={cn(
          "@container/filter flex min-w-0 flex-1 flex-wrap items-start gap-2",
          fields.length > 0 && "basis-[28rem] @max-[64rem]/filters:basis-full",
        )}
      >
        {fields.length > 0 && (
          <GlassSelect
            label={t("filter_bar.add")}
            placeholder={t("filter_bar.add")}
            options={fields}
            value={null}
            effects={false}
            tempo="quick"
            className="filter-field w-full! @min-[25rem]/filter:w-44! [&>div]:sr-only"
            onValueChange={(key) => {
              if (!key) return;
              setInput(`${key}:`);
              setOpen(true);
              // Select 收起时先归还焦点，下一帧再交给值输入框。
              requestAnimationFrame(() => inputRef.current?.focus());
            }}
          />
        )}
        <div
          ref={anchorRef}
          data-glass-host={glassOn ? "" : undefined}
          className={cn(
            "flex min-h-10 min-w-0 flex-1 cursor-text flex-wrap items-center gap-1.5 rounded-lg border border-input bg-background px-2.5 py-1.5 transition-colors focus-within:border-ring focus-within:ring-2 focus-within:ring-ring/30",
            fields.length > 0 && "min-h-12 basis-48 rounded-3xl px-4",
            className,
          )}
          onClick={() => inputRef.current?.focus()}
        >
          {glassOn && <GlassPopupAnchor popup={glassPopup} />}
          {tokens.length === 0 && <Search className="size-4 shrink-0 text-muted-foreground" />}
          {tokens.map((tk, i) => {
            const label = tokenLabel(tk);
            return (
              <Badge
                key={`${tk.key ?? "kw"}:${tk.value}:${i}`}
                variant="outline"
                className={cn("h-7 max-w-full gap-1 pr-0.5", label.free && "border-dashed")}
              >
                <span className="text-muted-foreground">{label.k}</span>
                <TruncatedText className="min-w-0 max-w-40">{label.v}</TruncatedText>
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-xs"
                  aria-label={t("filter_bar.remove_token")}
                  className="rounded-full"
                  onClick={(e) => {
                    e.stopPropagation();
                    removeToken(i);
                  }}
                >
                  <X />
                </Button>
              </Badge>
            );
          })}
          <ComboboxPrimitive.Input
            ref={inputRef}
            placeholder={tokens.length === 0 ? placeholder : undefined}
            /* placeholder 会在输入 token 后消失，不能当可访问名：单独给一个稳定的 aria-label */
            aria-label={placeholder ?? t("common.search")}
            autoComplete="off"
            spellCheck={false}
            className={cn(
              "flex-1 bg-transparent text-ellipsis text-sm outline-none placeholder:text-muted-foreground/60 pointer-coarse:text-base",
              tokens.length > 0 ? "min-w-20" : "min-w-[min(8rem,100%)]",
            )}
            onFocus={() => setOpen(true)}
            onKeyDown={onKeyDown}
          />
          {tokens.length > 0 && (
            <Button
              type="button"
              variant="ghost"
              size="xs"
              className="min-w-0"
              onClick={(e) => {
                e.stopPropagation();
                clearTokens();
                setInput("");
              }}
            >
              <X data-icon="inline-start" />
              {t("filter_bar.clear_all")}
            </Button>
          )}
        </div>
      </div>
      <ComboboxContent
        anchor={anchorRef}
        data-glass-popup={glassOn ? "" : undefined}
        data-glass-skip={glassOn ? "" : undefined}
        onAnimationEndCapture={glassOn ? finishExit : undefined}
        className="w-72 data-[chips=true]:min-w-0"
      >
        {glassOn && <GlassPopupSurface popup={glassPopup} />}
        <div className="px-2 pt-2 pb-1 text-xs text-muted-foreground">
          {loading ? t("filter_bar.loading_options") : heading}
        </div>
        {loading && rows.length === 0 ? (
          <div className="flex items-center gap-2 px-2 pb-2 text-xs text-muted-foreground">
            <Spinner />
            {t("filter_bar.loading_options")}
          </div>
        ) : (
          <>
            <ComboboxEmpty>{t("filter_bar.no_options")}</ComboboxEmpty>
            <ComboboxList>
              {(row: SuggestionRow, index: number) => (
                <ComboboxItem
                  key={rowKey(row)}
                  value={row}
                  style={draft ? ({ "--glass-i": index } as CSSProperties) : undefined}
                >
                  {row.kind === "facet" ? (
                    <>
                      <span className="font-medium">{row.facet.label}</span>
                      <span className="text-xs text-muted-foreground">{row.facet.key}:</span>
                    </>
                  ) : (
                    <TruncatedText>{rowText(row)}</TruncatedText>
                  )}
                </ComboboxItem>
              )}
            </ComboboxList>
          </>
        )}
      </ComboboxContent>
    </Combobox>
  );
}
