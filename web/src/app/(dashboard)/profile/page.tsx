"use client";

import { useState } from "react";
import { api } from "@/lib/api-client";
import { useAuth } from "@/lib/auth-context";
import { useT } from "@/lib/i18n";
import type { DetailedUser } from "@/lib/types";
import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar";
import { Badge } from "@/components/ui/badge";
import { SaveButton } from "@/components/shared/save-button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { ClearableInput } from "@/components/glass/clearable-input";
import { Input } from "@/components/ui/input";
import { Field, FieldDescription, FieldGroup, FieldLabel } from "@/components/ui/field";
import { PageHeader } from "@/components/page-header";
import { PermissionGuard } from "@/components/permission-guard";
import { formatDate } from "@/lib/utils";

function ProfilePageContent({ user }: { user: DetailedUser }) {
  const { applyProfileName } = useAuth();
  const t = useT();
  const [name, setName] = useState(user.name ?? "");

  const initials = (user.name ?? user.email ?? "U")
    .split(" ")
    .map((n) => n[0])
    .join("")
    .toUpperCase()
    .slice(0, 2);

  return (
    <div className="space-y-8">
      <PageHeader title={t("profile.title")} description={t("profile.subtitle")} />

      <div className="grid gap-6 lg:grid-cols-[1fr_1.5fr]">
        <Card>
          <CardHeader>
            <CardTitle className="font-display">{t("profile.account_info")}</CardTitle>
          </CardHeader>
          <CardContent>
            <div className="flex flex-col items-center text-center gap-4">
              <Avatar size="lg" className="size-20">
                {user.avatar && <AvatarImage src={user.avatar} alt={user.name ?? ""} />}
                <AvatarFallback className="bg-secondary text-2xl font-medium">
                  {initials}
                </AvatarFallback>
              </Avatar>
              <div className="space-y-2">
                <div>
                  <p className="font-display text-lg font-medium">
                    {user.name ?? t("profile.unnamed")}
                  </p>
                  <p className="text-sm text-muted-foreground">{user.email ?? "—"}</p>
                </div>
                <Badge variant="secondary" className="text-xs">
                  {t(`permission.${user.permission}`)}
                </Badge>
                {user.createdAt && (
                  <p className="text-xs text-muted-foreground">
                    {t("profile.joined").replace("{date}", formatDate(user.createdAt))}
                  </p>
                )}
              </div>
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="font-display">{t("profile.update")}</CardTitle>
          </CardHeader>
          <CardContent>
            <FieldGroup className="max-w-md">
              <Field>
                <FieldLabel htmlFor="profile-name">{t("profile.name")}</FieldLabel>
                <ClearableInput
                  id="profile-name"
                  value={name}
                  onValueChange={setName}
                  placeholder={t("profile.name_placeholder")}
                />
              </Field>
              <Field data-disabled>
                <FieldLabel htmlFor="profile-email">{t("profile.email")}</FieldLabel>
                <Input id="profile-email" value={user.email ?? ""} disabled />
                <FieldDescription>{t("profile.email_oauth_hint")}</FieldDescription>
              </Field>
              <Field orientation="horizontal">
                <SaveButton
                  value={name}
                  onSave={async (draft) => {
                    const saved = await api.updateProfileName(user, draft);
                    applyProfileName(saved);
                    return draft;
                  }}
                  disabled={name === (user.name ?? "")}
                  label={t("common.save")}
                  successMessage={t("profile.updated")}
                  errorTitle={t("profile.update_error")}
                />
              </Field>
            </FieldGroup>
          </CardContent>
        </Card>
      </div>
    </div>
  );
}

// 个人资料写接口要求 PermissionUser：demo/pending 直接访问 URL 时页面必须给出
// 与导航一致的拒绝态，而不是渲染一个提交会被后端拒绝的表单。
export default function ProfilePage() {
  const { user } = useAuth();
  return (
    <PermissionGuard>{user && <ProfilePageContent key={user.id} user={user} />}</PermissionGuard>
  );
}
