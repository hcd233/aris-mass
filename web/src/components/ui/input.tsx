"use client";

import type * as React from "react";
import { GlassInput, type GlassInputSize } from "@/components/liquid-glass/glass-input";
import { cn } from "@/lib/utils";

/**
 * 套件的 Input 吞掉原生 `onChange`，只把新值交回来。现有 39 处调用点全部只读
 * `e.target.value`，所以这里合成一个最小事件；需要别的字段就改用 `onValueChange`。
 */
type InputChangeEvent = { target: { value: string }; currentTarget: { value: string } };

type InputProps = Omit<React.ComponentProps<"input">, "size" | "onChange" | "onValueChange"> & {
  /** 32 / 40 / 48 px 高，默认 40 */
  size?: GlassInputSize;
  onChange?: (event: InputChangeEvent) => void;
  onValueChange?: (value: string) => void;
};

/**
 * 玻璃输入框：宽度默认撑满容器（套件默认 18rem），`className` 同时落在玻璃外壳与内部
 * 原生输入框上——调用点既有管宽高的（`w-24`），也有管原生输入框的（`[appearance:textfield]`）。
 * 不默认开 `clearable`：多数是表单字段，清空水滴会挤掉宽度。
 */
function Input({
  className,
  size = "md",
  value,
  defaultValue,
  onChange,
  onValueChange,
  ...props
}: InputProps) {
  // 套件外壳是 shrink-0，旧的 Input 靠 min-w-0 在 flex 行里收缩，这里补回来；
  // 宽度沿用套件自己的判定：调用点给了宽度类就不再补 w-full，避免两者打架
  const width = /(^|\s)!?(w-|max-w-full)/.test(className ?? "") ? "" : "w-full";
  return (
    <GlassInput
      size={size}
      className={cn(width, "min-w-0 shrink!", className)}
      // 套件按视口宽度切字号（sm:text-sm），触屏平板会掉到 16px 以下
      inputClassName={cn("pointer-coarse:text-base", className)}
      clearable={false}
      // 套件的 value / defaultValue 只收 string；原生 input 允许 number，DOM 本来也会转成字符串
      value={value === undefined ? undefined : String(value)}
      defaultValue={defaultValue === undefined ? undefined : String(defaultValue)}
      onValueChange={(next) => {
        onValueChange?.(next);
        onChange?.({ target: { value: next }, currentTarget: { value: next } });
      }}
      {...props}
    />
  );
}

export { Input };
