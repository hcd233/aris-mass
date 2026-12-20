"use client";

import { useAuditList } from "@/app/(dashboard)/audit/use-audit-list";
import { api } from "@/lib/api-client";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Footprints } from "lucide-react";
import { PaginationBar } from "@/components/pagination-bar";
import { useI18n } from "@/lib/i18n";
import { PageHeader } from "@/components/page-header";
import { PermissionGuard } from "@/components/permission-guard";
import { TimeRangePicker } from "@/components/ui/time-range-picker";
import { FilterBar } from "@/components/filter-bar/filter-bar";
import { formatDateTime } from "@/lib/utils";
import { TruncatedText } from "@/components/truncated-text";

export default function DemoAccessAuditPage() {
  const { t } = useI18n();
  const actionLabelMap: Record<string, string> = {
    login: t("demo_access_audit.action_login"),
    login_denied: t("demo_access_audit.action_login_denied"),
    module_access: t("demo_access_audit.action_module_access"),
    module_denied: t("demo_access_audit.action_module_denied"),
  };
  const reasonLabelMap: Record<string, string> = {
    login_disabled: t("demo_access_audit.reason_login_disabled"),
    no_demo_user: t("demo_access_audit.reason_no_demo_user"),
    module_closed: t("demo_access_audit.reason_module_closed"),
  };
  // 模块名与 Demo 配置页共用 demo.module_* 文案（后端存的是模块键，直接展示会露出 sessions/audit 这类键名）；
  // 未知模块回退键名，后端新增模块时前端不至于显示空白
  const moduleLabel = (module: string) => (module ? t(`demo.module_${module}`, module) : "—");

  const { timeRange, filterBar, logs, pageInfo, loading, onPageChange } = useAuditList({
    persistKey: "dashboard.demoAccessAudit",
    errorTitle: t("common.error"),
    placeholder: t("demo_access_audit.search_placeholder"),
    list: api.listDemoAccessAudits,
    loadOptions: async (params) => {
      const rsp = await api.listDemoAccessAuditOptions(params);
      // 登录类记录 module 为空串，distinct 结果会带上它：作为筛选项只会得到一个空白条目
      return (rsp.items ?? []).filter((v) => v !== "");
    },
    facets: [
      {
        key: "action",
        label: t("demo_access_audit.filter_action"),
        formatValue: (v) => actionLabelMap[v] ?? v,
      },
      {
        key: "module",
        label: t("demo_access_audit.filter_module"),
        formatValue: moduleLabel,
      },
    ],
  });

  const actionBadgeVariant = (action: string) => {
    switch (action) {
      case "login":
        return "secondary" as const;
      case "module_access":
        return "default" as const;
      case "login_denied":
      case "module_denied":
        return "destructive" as const;
      default:
        return "secondary" as const;
    }
  };

  return (
    <PermissionGuard adminOnly>
      <div className="space-y-8">
        <PageHeader
          title={t("demo_access_audit.page_title")}
          description={t("demo_access_audit.page_subtitle")}
        />

        <Card>
          <CardHeader>
            <CardTitle className="font-display">{t("demo_access_audit.logs_title")}</CardTitle>
          </CardHeader>
          <CardContent>
            {/* Filters — faceted bar */}
            <div className="@container/filters mb-4 flex flex-wrap items-center gap-3">
              <TimeRangePicker {...timeRange} />
              <FilterBar {...filterBar} />
            </div>

            {loading ? (
              <div className="space-y-3">
                {Array.from({ length: 5 }).map((_, i) => (
                  <Skeleton key={i} className="h-10 w-full" />
                ))}
              </div>
            ) : logs.length === 0 ? (
              <div className="flex flex-col items-center justify-center py-12 text-center">
                <Footprints className="mb-3 size-10 text-muted-foreground/50" />
                <p className="text-sm text-muted-foreground">{t("demo_access_audit.no_logs")}</p>
              </div>
            ) : (
              <Table fit>
                <TableHeader>
                  <TableRow>
                    <TableHead className="w-[11rem]">{t("demo_access_audit.time")}</TableHead>
                    <TableHead className="w-[9.5rem]">{t("demo_access_audit.action")}</TableHead>
                    <TableHead className="w-[6.5rem]">{t("demo_access_audit.module")}</TableHead>
                    {/* 路径不声明宽度：fixed 布局把剩余空间全给它（最长的值在这一列） */}
                    <TableHead>{t("demo_access_audit.path")}</TableHead>
                    <TableHead className="w-[6rem]">{t("demo_access_audit.ip")}</TableHead>
                    <TableHead className="w-[8rem]">{t("demo_access_audit.user_agent")}</TableHead>
                    <TableHead className="w-[6rem]">{t("demo_access_audit.reason")}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {logs.map((log) => (
                    <TableRow
                      key={log.id}
                      className={
                        log.action === "login_denied" || log.action === "module_denied"
                          ? "bg-destructive/5"
                          : ""
                      }
                    >
                      <TableCell className="whitespace-nowrap text-muted-foreground">
                        {formatDateTime(log.createdAt)}
                      </TableCell>
                      <TableCell>
                        <Badge variant={actionBadgeVariant(log.action)} className="text-xs">
                          {actionLabelMap[log.action] ?? log.action}
                        </Badge>
                      </TableCell>
                      <TableCell className="text-muted-foreground">
                        {moduleLabel(log.module)}
                      </TableCell>
                      <TableCell className="max-w-[220px] font-mono text-xs">
                        <TruncatedText className="block text-left">{log.path || "—"}</TruncatedText>
                      </TableCell>
                      <TableCell className="font-mono text-xs text-muted-foreground">
                        {log.ip || "—"}
                      </TableCell>
                      <TableCell className="max-w-[180px] text-xs text-muted-foreground">
                        <TruncatedText className="block text-left">
                          {log.userAgent || "—"}
                        </TruncatedText>
                      </TableCell>
                      <TableCell className="text-xs text-muted-foreground">
                        {log.reason ? (reasonLabelMap[log.reason] ?? log.reason) : "—"}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}

            <PaginationBar
              pageInfo={pageInfo}
              onChange={onPageChange}
              totalLabel={t("pagination.logs")}
            />
          </CardContent>
        </Card>
      </div>
    </PermissionGuard>
  );
}
