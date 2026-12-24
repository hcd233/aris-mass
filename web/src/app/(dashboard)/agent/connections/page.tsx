"use client";

import { AgentReader } from "@/components/agent/agent-reader";
import { useAgentSession } from "@/components/agent/use-agent-session";
import { PermissionGuard } from "@/components/permission-guard";
import { useAuth } from "@/lib/auth-context";

function Connections({ userId }: { userId: number }) {
  const view = useAgentSession(userId);
  return <AgentReader view={view} />;
}

export default function AgentConnectionsPage() {
  const { user } = useAuth();
  return (
    <PermissionGuard>{user && <Connections key={user.id} userId={user.id} />}</PermissionGuard>
  );
}
