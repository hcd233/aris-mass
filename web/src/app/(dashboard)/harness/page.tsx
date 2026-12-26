"use client";

import { useCallback, useEffect, useState } from "react";
import { Pencil, Plus, Trash2 } from "lucide-react";
import { toast } from "sonner";

import { api } from "@/lib/api-client";
import { showErrorToast } from "@/lib/api-error-handler";
import { useAuth } from "@/lib/auth-context";
import { useT } from "@/lib/i18n";
import type { HarnessRuleItem } from "@/lib/types";
import { PageHeader } from "@/components/page-header";
import { PermissionGuard } from "@/components/permission-guard";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { RecordTabs } from "@/components/shared/record-tabs";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";

import { HarnessEvaluation } from "./harness-evaluation";

interface RuleDraft {
  id?: number;
  pattern: string;
  name: string;
}

const EMPTY_DRAFT: RuleDraft = { pattern: "", name: "" };

function HarnessRules() {
  const t = useT();
  const [rules, setRules] = useState<HarnessRuleItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [draft, setDraft] = useState<RuleDraft | null>(null);
  const [deleting, setDeleting] = useState<HarnessRuleItem | null>(null);
  const [previewUA, setPreviewUA] = useState("");
  const [previewResult, setPreviewResult] = useState<{
    harness: string;
    rule?: HarnessRuleItem;
  } | null>(null);
  const [previewing, setPreviewing] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const rsp = await api.listHarnessRules();
      setRules(rsp.rules ?? []);
    } catch (err) {
      showErrorToast(err);
    } finally {
      setLoading(false);
    }
  }, []);

  /* eslint-disable react-hooks/set-state-in-effect -- 首次挂载即拉取规则列表，属于异步取数的必然 setState */
  useEffect(() => {
    void load();
  }, [load]);
  /* eslint-enable react-hooks/set-state-in-effect */

  const save = useCallback(async () => {
    if (!draft) return;
    setSaving(true);
    try {
      const body = { pattern: draft.pattern, name: draft.name };
      if (draft.id) {
        await api.updateHarnessRule(draft.id, body);
      } else {
        await api.createHarnessRule(body);
      }
      toast.success(t("harness.saved"));
      setDraft(null);
      await load();
    } catch (err) {
      showErrorToast(err);
    } finally {
      setSaving(false);
    }
  }, [draft, load, t]);

  const remove = useCallback(async () => {
    if (!deleting) return;
    try {
      await api.deleteHarnessRule(deleting.id);
      toast.success(t("harness.deleted"));
      setDeleting(null);
      await load();
    } catch (err) {
      showErrorToast(err);
    }
  }, [deleting, load, t]);

  const preview = useCallback(async () => {
    if (!previewUA.trim()) return;
    setPreviewing(true);
    try {
      const rsp = await api.previewHarnessRule(previewUA.trim());
      setPreviewResult({ harness: rsp.harness, rule: rsp.rule });
    } catch (err) {
      showErrorToast(err);
    } finally {
      setPreviewing(false);
    }
  }, [previewUA]);

  return (
    <div className="flex min-w-0 flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="min-w-0 flex-1 basis-64 text-sm leading-relaxed text-muted-foreground">
          {t("harness.subtitle")}
        </p>
        <Button size="sm" onClick={() => setDraft({ ...EMPTY_DRAFT })}>
          <Plus data-icon="inline-start" />
          {t("harness.add")}
        </Button>
      </div>

      <div className="flex flex-col gap-2">
        <Label htmlFor="harness-preview">{t("harness.preview")}</Label>
        <div className="flex flex-col gap-2 @xs:flex-row @xs:items-center">
          <Input
            id="harness-preview"
            value={previewUA}
            onChange={(e) => setPreviewUA(e.target.value)}
            placeholder={t("harness.preview_placeholder")}
            className="font-mono"
          />
          <Button
            variant="outline"
            onClick={() => void preview()}
            disabled={previewing || !previewUA.trim()}
          >
            {t("harness.preview_action")}
          </Button>
        </div>
        {previewResult && (
          <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
            <Badge variant={previewResult.harness === "Other" ? "outline" : "secondary"}>
              {previewResult.harness}
            </Badge>
            <span className="wrap-anywhere">
              {previewResult.rule
                ? `${t("harness.preview_hit")} ${previewResult.rule.pattern} → ${previewResult.rule.name}`
                : t("harness.preview_other")}
            </span>
          </div>
        )}
      </div>

      <Table fit>
        <TableHeader>
          <TableRow>
            <TableHead>
              <span className="@sm:hidden">{t("harness.name")} / </span>
              {t("harness.pattern")}
            </TableHead>
            <TableHead className="hidden w-36 @sm:table-cell @xl:w-56 @3xl:w-80">
              {t("harness.name")}
            </TableHead>
            <TableHead className="w-24">
              <span className="sr-only">{t("harness.actions")}</span>
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rules.map((rule) => (
            <TableRow key={rule.id}>
              <TableCell className="whitespace-normal wrap-anywhere">
                <div className="font-medium @sm:hidden">{rule.name}</div>
                <span className="font-mono text-xs">{rule.pattern}</span>
              </TableCell>
              <TableCell className="hidden whitespace-normal wrap-anywhere @sm:table-cell">
                {rule.name}
              </TableCell>
              <TableCell>
                <div className="flex items-center gap-1">
                  <Button
                    size="icon"
                    variant="ghost"
                    aria-label={t("harness.edit")}
                    onClick={() =>
                      setDraft({
                        id: rule.id,
                        pattern: rule.pattern,
                        name: rule.name,
                      })
                    }
                  >
                    <Pencil className="size-4" />
                  </Button>
                  <Button
                    size="icon"
                    variant="ghost"
                    aria-label={t("harness.delete")}
                    onClick={() => setDeleting(rule)}
                  >
                    <Trash2 className="size-4" />
                  </Button>
                </div>
              </TableCell>
            </TableRow>
          ))}
          {!loading && rules.length === 0 && (
            <TableRow>
              <TableCell colSpan={3} className="text-center text-sm text-muted-foreground">
                {t("harness.empty")}
              </TableCell>
            </TableRow>
          )}
        </TableBody>
      </Table>

      <Dialog open={draft !== null} onOpenChange={(open) => !open && setDraft(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{draft?.id ? t("harness.edit") : t("harness.add")}</DialogTitle>
          </DialogHeader>
          <div className="space-y-3">
            <div className="space-y-1.5">
              <Label htmlFor="harness-pattern">{t("harness.pattern")}</Label>
              <Input
                id="harness-pattern"
                value={draft?.pattern ?? ""}
                onChange={(e) => setDraft((d) => (d ? { ...d, pattern: e.target.value } : d))}
                placeholder="deepseek-harness/"
                className="font-mono"
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="harness-name">{t("harness.name")}</Label>
              <Input
                id="harness-name"
                value={draft?.name ?? ""}
                onChange={(e) => setDraft((d) => (d ? { ...d, name: e.target.value } : d))}
                placeholder="DSH"
              />
            </div>
          </div>
          <DialogFooter>
            <Button variant="ghost" onClick={() => setDraft(null)}>
              {t("harness.cancel")}
            </Button>
            <Button
              onClick={() => void save()}
              disabled={saving || !draft?.pattern || !draft?.name}
            >
              {t("harness.save")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <AlertDialog open={deleting !== null} onOpenChange={(open) => !open && setDeleting(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("harness.delete")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("harness.delete_confirm").replace("{pattern}", deleting?.pattern ?? "")}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("harness.cancel")}</AlertDialogCancel>
            <AlertDialogAction onClick={() => void remove()}>
              {t("harness.delete")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}

export default function HarnessPage() {
  const t = useT();
  const { isAdmin } = useAuth();

  return (
    <PermissionGuard>
      <div className="flex flex-col gap-5 md:gap-6">
        <PageHeader title={t("harness.title")} description={t("harness.description")} />
        <Card className="pt-4">
          <RecordTabs
            label={t("harness.title")}
            recordsLabel={t("harness.rules")}
            analysisLabel={t("harness.evaluation.title")}
            analysis={(range) => <HarnessEvaluation range={range} />}
          >
            {isAdmin() && <HarnessRules />}
          </RecordTabs>
        </Card>
      </div>
    </PermissionGuard>
  );
}
