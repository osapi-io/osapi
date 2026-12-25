import { useSearchParams } from "react-router-dom";
import { unwrap, usePolling } from "@/hooks/use-polling";
import { useAuth } from "@/hooks/use-auth";
import { useHealth } from "@/hooks/use-health";
import { shortFingerprint } from "@/lib/format";
import { AdmissionState } from "@/sdk/gen/schemas";
import type { Admission as Record } from "@/sdk/gen/schemas";
import { getAdmissions } from "@/sdk/gen/admission-api-admission/admission-api-admission";
import { ListPage } from "@/components/layout/list-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { HealthDot } from "@/components/ui/health-dot";
import { Text } from "@/components/ui/text";
import { Time } from "@/components/ui/time";

// The order in which a reader acts on the records: what waits for a decision
// first, then what is in, then what was kept out.
const order: string[] = Object.values(AdmissionState);

/**
 * Admission lists the admission records, the pending ones first, with a
 * chip for each state. A row opens the page of the machine,
 * /admission/<machine id>, which has its actions: Admit and Reject for a
 * pending host, Revoke and Delete. The list has none.
 */
export function Admission() {
  const { canCall } = useAuth();
  const [params] = useSearchParams();
  // A failed load shows as an error, as on the other pages, not as an
  // empty page that reads as no hosts.
  const admissions = usePolling(
    async () =>
      unwrap<{ items?: Record[] }>(
        await getAdmissions(),
        "Failed to fetch admission records",
      ).items ?? [],
    [],
    { enabled: canCall("GetAdmissions") },
  );
  // The count of the admitted machines is the API's, as on the dashboard;
  // the API leaves out an admitted of 0.
  const agents = useHealth().data?.agents;

  if (!canCall("GetAdmissions")) {
    return <PermissionDenied title="Admission" what="admission records" />;
  }

  const all = admissions.data ?? [];
  const state = params.get("status");
  const rows = all
    .filter((r) => !state || r.state === state)
    .sort(
      (a, b) =>
        order.indexOf(a.state) - order.indexOf(b.state) ||
        a.hostname.localeCompare(b.hostname),
    );

  return (
    <ListPage
      title="Admission"
      description="Admit, reject and revoke the hosts that ask to join."
      filter={{
        options: order.map((s) => ({
          value: s,
          count:
            s === AdmissionState.admitted
              ? agents && (agents.admitted ?? 0)
              : all.filter((r) => r.state === s).length,
        })),
        total: all.length,
      }}
      loading={admissions.loading}
      error={admissions.error}
      onRetry={admissions.refresh}
      rows={rows}
      getRowKey={(r) => r.machine_id}
      status={(r) => r.state}
      name={(r) => <span title={r.machine_id}>{r.hostname}</span>}
      nameHeader="Host"
      to={(r) => `/admission/${encodeURIComponent(r.machine_id)}`}
      empty="No host has asked to join. Start an agent, and it shows here."
      columns={[
        {
          header: "Last seen",
          cell: (r) => (
            <span className="inline-flex items-center gap-2">
              {r.last_seen ? <Time value={r.last_seen} /> : "never"}
              {!r.online && <HealthDot status={false} label="offline" />}
            </span>
          ),
        },
        {
          header: "Fingerprint",
          cell: (r) => (
            <Text variant="mono-muted" title={r.fingerprint}>
              {shortFingerprint(r.fingerprint)}
            </Text>
          ),
        },
      ]}
    />
  );
}
