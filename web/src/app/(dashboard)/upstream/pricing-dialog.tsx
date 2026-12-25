"use client";

import { useModelPrefill } from "./use-model-prefill";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Download } from "lucide-react";
import { Spinner } from "@/components/ui/spinner";
import { StateSwap } from "@/components/motion/state-swap";
import { useT } from "@/lib/i18n";
import { applyPricingPrefill } from "./prefill";
import type { PricingDTO } from "@/lib/types";
import { PricingEditor } from "./pricing-editor";

export interface PricingDialogProps {
  open: boolean;
  onOpenChange: (v: boolean) => void;
  /** 目标模型别名（仅说明文案用） */
  alias: string;
  /** 目标模型上游真名：models.dev 导入的查询键 */
  upstreamModel: string;
  value: PricingDTO;
  onChange: (p: PricingDTO) => void;
  saving: boolean;
  onSave: () => void;
}

/**
 * 定价弹窗：与「编辑模型配置」平级的独立操作，只改 PATCH /model 的 pricing 字段
 * （缺省=不修改），因此不会把规格字段一并回写。
 *
 * 「从 models.dev 导入」是显式按钮：命中后整体替换规则表并自动进入已计价；
 * 未命中/无 cost/上游不可达只给内联提示，不动表单，也不弹全局错误。
 */
export function PricingDialog({
  open,
  onOpenChange,
  alias,
  upstreamModel,
  value,
  onChange,
  saving,
  onSave,
}: PricingDialogProps) {
  const t = useT();
  const { busy: importing, run, invalidate, message } = useModelPrefill();
  const importPricing = () =>
    run(upstreamModel.trim(), (rsp) => applyPricingPrefill(rsp, onChange));
  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) invalidate();
        onOpenChange(next);
      }}
    >
      {/* 规则条数多时弹窗可能超出视口：正文整体可滚，勿依赖 DialogContent 默认居中裁切 */}
      <DialogContent className="max-h-[85dvh] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{t("upstream.pricing.title")}</DialogTitle>
          <DialogDescription className="min-h-[2.5rem]">
            {t("upstream.pricing.dialog_desc").replace("{alias}", alias)}
          </DialogDescription>
        </DialogHeader>

        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={saving || !upstreamModel.trim() || importing}
            onClick={importPricing}
          >
            <StateSwap
              active={importing}
              off={<Download data-icon="inline-start" />}
              on={<Spinner data-icon="inline-start" />}
            />
            {t("upstream.pricing.fetch")}
          </Button>
          <span className="text-xs text-muted-foreground">{t("upstream.pricing.standard")}</span>
          <span role="status" className="text-xs text-muted-foreground wrap-anywhere">
            {message}
          </span>
        </div>

        <PricingEditor
          value={value}
          onChange={(next) => {
            invalidate();
            onChange(next);
          }}
        />

        <DialogFooter>
          <Button
            variant="outline"
            onClick={() => {
              invalidate();
              onOpenChange(false);
            }}
          >
            {t("common.cancel")}
          </Button>
          <Button
            onClick={() => {
              invalidate();
              onSave();
            }}
            disabled={saving}
          >
            {saving ? t("common.saving") : t("common.save")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
