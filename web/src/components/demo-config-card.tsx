"use client";

import { useCallback, useEffect, useState } from "react";
import { api } from "@/lib/api-client";
import { showErrorToast } from "@/lib/api-error-handler";
import { DEMO_MODULES, normalizeDemoModules } from "@/lib/demo-modules";
import { useT } from "@/lib/i18n";
import type { DemoConfig, DemoModule } from "@/lib/types";
import { SaveButton } from "@/components/shared/save-button";
import { Button } from "@/components/ui/button";
import { GlassCheckbox } from "@/components/glass/choice";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Field, FieldLabel, FieldLegend, FieldSet, FieldTitle } from "@/components/ui/field";
import { Switch } from "@/components/ui/switch";

/** Demo 演示配置卡片：admin 配置 demo 登录开关与开放模块 */
export function DemoConfigCard() {
  const t = useT();
  const [config, setConfig] = useState<DemoConfig | null>(null);
  const [loadFailed, setLoadFailed] = useState(false);

  const fetchConfig = useCallback(async () => {
    setLoadFailed(false);
    try {
      const rsp = await api.getDemoConfig();
      setConfig(
        rsp.config ? { ...rsp.config, modules: normalizeDemoModules(rsp.config.modules) } : null,
      );
    } catch (err) {
      // 失败时保留可见的错误态与重试入口：整卡 return null 会让 admin 无从恢复
      setLoadFailed(true);
      showErrorToast(err, { title: t("demo.load_error") });
    }
  }, [t]);

  /* eslint-disable react-hooks/set-state-in-effect -- Config loading requires setting state from async fetch on mount */
  useEffect(() => {
    fetchConfig();
  }, [fetchConfig]);
  /* eslint-enable react-hooks/set-state-in-effect */

  const toggleModule = (module: DemoModule, open: boolean) => {
    setConfig((prev) => {
      if (!prev) return prev;
      const modules = open
        ? [...new Set([...prev.modules, module])]
        : prev.modules.filter((m) => m !== module);
      return { ...prev, modules };
    });
  };

  async function saveConfig(draft: DemoConfig) {
    const { loginEnabled, modules } = draft;
    const rsp = await api.updateDemoConfig({ config: { loginEnabled, modules } });
    if (!rsp.config) return;
    const saved = { ...rsp.config, modules: normalizeDemoModules(rsp.config.modules) };
    setConfig((current) => (current === draft ? saved : current));
    return saved;
  }

  if (!config) {
    if (!loadFailed) return null;
    return (
      <Card>
        <CardHeader>
          <CardTitle className="font-display">{t("demo.config_title")}</CardTitle>
        </CardHeader>
        <CardContent className="flex items-center justify-between gap-3">
          <p className="text-sm text-muted-foreground">{t("demo.load_error")}</p>
          <Button variant="outline" size="sm" onClick={() => void fetchConfig()}>
            {t("common.retry")}
          </Button>
        </CardContent>
      </Card>
    );
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="font-display">{t("demo.config_title")}</CardTitle>
      </CardHeader>
      <CardContent className="flex flex-col gap-5">
        <p className="text-sm text-muted-foreground">{t("demo.config_desc")}</p>

        <Field orientation="horizontal" className="w-auto">
          <Switch
            id="demo-login-enabled"
            checked={config.loginEnabled}
            onCheckedChange={(checked) =>
              setConfig((prev) => (prev ? { ...prev, loginEnabled: checked } : prev))
            }
          />
          <FieldLabel htmlFor="demo-login-enabled" className="min-w-20">
            {t("demo.login_enabled")}
          </FieldLabel>
        </Field>

        <FieldSet>
          <FieldLegend variant="label">{t("demo.modules")}</FieldLegend>
          <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
            {DEMO_MODULES.map((module) => (
              <FieldLabel key={module} htmlFor={`demo-module-${module}`}>
                <Field orientation="horizontal">
                  <GlassCheckbox
                    id={`demo-module-${module}`}
                    checked={config.modules.includes(module)}
                    onCheckedChange={(checked) => toggleModule(module, checked)}
                  />
                  <FieldTitle>{t(`demo.module_${module}`)}</FieldTitle>
                </Field>
              </FieldLabel>
            ))}
          </div>
        </FieldSet>

        <div className="flex justify-end">
          <SaveButton
            value={config}
            onSave={saveConfig}
            label={t("demo.save")}
            successMessage={t("demo.save_success")}
            errorTitle={t("demo.save_error")}
          />
        </div>
      </CardContent>
    </Card>
  );
}
