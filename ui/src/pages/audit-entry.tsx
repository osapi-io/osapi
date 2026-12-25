import { useParams } from "react-router-dom";
import { AuditDetail } from "@/components/domain/audit-detail";
import { DetailPage } from "@/components/layout/detail-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { Time } from "@/components/ui/time";
import { useAuth } from "@/hooks/use-auth";
import { unwrap, usePolling } from "@/hooks/use-polling";
import { auditOperation, auditResult } from "@/lib/audit";
import { getAuditLogByID } from "@/sdk/gen/audit-log-api-audit/audit-log-api-audit";
import type { AuditEntryResponse } from "@/sdk/gen/schemas";

/**
 * AuditEntryPage is one entry of the audit log at /audit/<id>, as osapi
 * client audit get prints it, then Raw. An entry does not change, so the
 * page reads it once.
 */
export function AuditEntryPage() {
  const { id = "" } = useParams();
  const { canCall } = useAuth();
  const entry = usePolling(
    async () =>
      unwrap<AuditEntryResponse>(
        await getAuditLogByID(id),
        "Failed to fetch the audit entry",
      ).entry,
    [id],
    { enabled: canCall("GetAuditLogByID"), intervalMs: 0 },
  );

  if (!canCall("GetAuditLogByID")) {
    return <PermissionDenied title="Audit entry" what="audit entries" />;
  }

  const e = entry.data;
  return (
    <DetailPage
      parent={{ label: "Audit Log", to: "/audit" }}
      title={e ? auditOperation(e) : id}
      status={e ? auditResult(e.response_code) : undefined}
      subtitle={
        e && (
          <span className="flex flex-wrap items-center gap-x-2">
            <span className="font-mono text-code">{e.user}</span>·
            <Time value={e.timestamp} absolute />· HTTP {e.response_code}
          </span>
        )
      }
      loading={entry.loading}
      error={entry.error}
      onRetry={entry.refresh}
      raw={e}
      tabs={
        e
          ? [
              {
                id: "overview",
                label: "Overview",
                content: <AuditDetail entry={e} />,
              },
            ]
          : []
      }
    />
  );
}
