import type { TimelineItem } from "@/components/domain/timeline";
import { useAuth } from "@/hooks/use-auth";
import { unwrap, usePolling } from "@/hooks/use-polling";
import { auditItem } from "@/lib/timeline";
import type { AuditEntry, ListAuditResponse } from "@/sdk/gen/schemas";
import { getAuditLogs } from "@/sdk/gen/audit-log-api-audit/audit-log-api-audit";

/**
 * useAuditTimeline is what people and osapi did to one thing, as events of a
 * timeline: for each text of operations, the newest 20 writes of the audit
 * log whose path or operation has it, such as "reconciler/cluster/" or
 * "cert.", without a repeat. target asks the API for only the entries of
 * one target, such as the name of a certificate. keep leaves out the
 * entries of other things that no filter of the API selects. The events
 * are newest first. A role without GetAuditLogs reads nothing and gets no
 * event.
 */
export function useAuditTimeline(
  operations: string | string[],
  enabled = true,
  keep: (e: AuditEntry) => boolean = () => true,
  target?: string,
) {
  const { canCall } = useAuth();
  const ops = typeof operations === "string" ? [operations] : operations;
  const polled = usePolling(
    async () => {
      const pages = await Promise.all(
        ops.map(async (operation) =>
          unwrap<ListAuditResponse>(
            await getAuditLogs({ writes: true, operation, target, limit: 20 }),
            "Failed to read the audit log",
          ),
        ),
      );
      const byID = new Map(
        pages.flatMap((p) => p.items ?? []).map((e) => [e.id, e]),
      );
      return [...byID.values()].sort(
        (a, b) => Date.parse(b.timestamp) - Date.parse(a.timestamp),
      );
    },
    [ops.join("\n"), target],
    { enabled: enabled && ops.length > 0 && canCall("GetAuditLogs") },
  );
  const items: TimelineItem[] = (polled.data ?? []).filter(keep).map(auditItem);
  return { items, error: polled.error, refresh: polled.refresh };
}
