import { useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { unwrap, usePolling } from "@/hooks/use-polling";
import { useAuth } from "@/hooks/use-auth";
import { DetailPage } from "@/components/layout/detail-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { Timeline } from "@/components/domain/timeline";
import {
  AdmissionActions,
  AdmissionCard,
} from "@/components/domain/admission-card";
import { Text } from "@/components/ui/text";
import { TextLink } from "@/components/ui/text-link";
import { eventItem } from "@/lib/timeline";
import { shortFingerprint } from "@/lib/format";
import type { Admission, AgentInfo } from "@/sdk/gen/schemas";
import { getAdmission } from "@/sdk/gen/admission-api-admission/admission-api-admission";
import { getAgentDetails } from "@/sdk/gen/agent-management-api-agent-operations/agent-management-api-agent-operations";

// The events of the timeline of an agent that the controller writes when it
// decides the admission of its machine.
const admissionEvents = new Set([
  "enrollment_requested",
  "admitted",
  "rejected",
  "revoked",
  "deleted",
  "refused",
]);

/**
 * MachinePage is one admission record at /admission/<machine id>: the
 * record, with Admit and Reject for a pending host and Revoke and Delete in
 * the menu; Timeline, the admission events of the timeline of its agent and
 * the admission actions of people from the audit log; and Raw.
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
  // The timeline of the agent of the machine. A machine that no agent
  // registers now, such as a revoked one, has none: the read fails, and
  // the page shows no event of it.
  const agent = usePolling(
    async () =>
      unwrap<AgentInfo>(
        await getAgentDetails(machineId),
        "Failed to fetch the agent",
      ),
    [machineId],
    { enabled: canCall("GetAdmission") && canCall("GetAgentDetails") },
  );

  if (!canCall("GetAdmission")) {
    return <PermissionDenied title={machineId} what="admission records" />;
  }

  const r = record.data;
  const refresh = () => {
    void record.refresh();
    void agent.refresh();
  };
  const events = (agent.data?.timeline ?? [])
    .filter((ev) => admissionEvents.has(ev.event))
    .map(eventItem);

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
                    items={events}
                    auditPath={`/api/admission/${machineId}`}
                    caption="The admission events of the agent, and the actions of people"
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
