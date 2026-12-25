import { useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { unwrap, usePolling } from "@/hooks/use-polling";
import { useAuth } from "@/hooks/use-auth";
import { useTimeline } from "@/hooks/use-timeline";
import { DetailPage } from "@/components/layout/detail-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { Timeline } from "@/components/domain/timeline";
import {
  AdmissionActions,
  AdmissionCard,
} from "@/components/domain/admission-card";
import { Text } from "@/components/ui/text";
import { TextLink } from "@/components/ui/text-link";
import { shortFingerprint } from "@/lib/format";
import type { Admission } from "@/sdk/gen/schemas";
import { getAdmission } from "@/sdk/gen/admission-api-admission/admission-api-admission";

/**
 * MachinePage is one admission record at /admission/<machine id>: the
 * record, with Admit and Reject for a pending host and Revoke and Delete in
 * the menu; Timeline, the timeline of the machine from GET /api/timeline;
 * and Raw.
 */
export function MachinePage() {
  const { machineId = "" } = useParams();
  const { canCall } = useAuth();
  const navigate = useNavigate();
  const [actionError, setActionError] = useState<string | null>(null);

  const record = usePolling(
    async () =>
      unwrap<Admission>(
        await getAdmission(machineId),
        "Failed to fetch the admission record",
      ),
    [machineId],
    { enabled: canCall("GetAdmission") },
  );
  const timeline = useTimeline({ machine: machineId });

  if (!canCall("GetAdmission")) {
    return <PermissionDenied title={machineId} what="admission records" />;
  }

  const r = record.data;
  const refresh = () => {
    void record.refresh();
    void timeline.refresh();
  };

  return (
    <DetailPage
      parent={{ label: "Admission", to: "/admission" }}
      title={r?.hostname || machineId}
      status={r?.state}
      subtitle={
        r && (
          <span className="flex flex-wrap gap-x-4">
            <Text variant="mono-muted">{r.machine_id}</Text>
            <span title={r.fingerprint}>{shortFingerprint(r.fingerprint)}</span>
            {r.online && (
              <TextLink to={`/agents/${encodeURIComponent(r.hostname)}`}>
                agent
              </TextLink>
            )}
          </span>
        )
      }
      actions={
        r &&
        canCall("AdmitMachine") && (
          <AdmissionActions
            record={r}
            onDone={(err, what) => {
              setActionError(err);
              if (!err && what === "Delete") void navigate("/admission");
              else refresh();
            }}
          />
        )
      }
      loading={record.loading}
      error={record.error}
      onRetry={record.refresh}
      actionError={actionError}
      raw={r}
      tabs={
        r
          ? [
              {
                id: "overview",
                label: "Overview",
                content: (
                  <AdmissionCard
                    record={r}
                    canWrite={canCall("AdmitMachine")}
                    onRefresh={refresh}
                  />
                ),
              },
              {
                id: "timeline",
                label: "Timeline",
                content: (
                  <Timeline
                    items={timeline.items}
                    error={timeline.error}
                    caption="The events of the agent of the machine, and its admission in the audit log"
                    empty="No events yet"
                  />
                ),
              },
            ]
          : []
      }
    />
  );
}
