"use client";

import { useState } from "react";
import { api } from "@/lib/api-client";
import { showErrorToast } from "@/lib/api-error-handler";
import { useI18n } from "@/lib/i18n";
import type { PricingDTO } from "@/lib/types";
import { toast } from "sonner";
import { emptyPricing } from "./shared";

/** 定价弹窗目标：分组行与平铺行都满足的最小形状（导入用上游真名） */
export interface PricingTarget {
  id: number;
  alias: string;
  upstreamModel: string;
}

/**
 * 定价弹窗状态与保存：定价是模型行的平级操作，只作用于已保存模型。
 * onSaved 在保存成功、弹窗关闭后调用（页面据此刷新两条列表链路）。
 */
export function usePricingDialog(onSaved: () => void) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const [target, setTarget] = useState<PricingTarget | null>(null);
  const [form, setForm] = useState<PricingDTO>(emptyPricing);
  const [saving, setSaving] = useState(false);

  // 两个视图的行形状不同，这里收窄为导入/展示所需字段
  const openFor = (m: PricingTarget & { pricing?: PricingDTO }) => {
    setTarget({ id: m.id, alias: m.alias, upstreamModel: m.upstreamModel });
    setForm(m.pricing ?? emptyPricing);
    setOpen(true);
  };

  const save = async () => {
    if (!target) return;
    setSaving(true);
    try {
      // 只发 pricing 字段：其余字段缺省=不修改，避免用行内旧快照覆盖并发的规格编辑
      await api.updateModel(target.id, { pricing: form });
      toast.success(t("upstream.pricing.saved"));
      setOpen(false);
      onSaved();
    } catch (err) {
      showErrorToast(err, { title: t("upstream.pricing.save_error") });
    } finally {
      setSaving(false);
    }
  };

  return { open, setOpen, target, form, setForm, saving, openFor, save };
}
