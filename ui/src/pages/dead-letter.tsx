import { Link, useParams } from "react-router-dom";
import { Host } from "@/components/domain/host";
import { DetailPage } from "@/components/layout/detail-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { KVList } from "@/components/ui/kv-list";
import { Time } from "@/components/ui/time";
import { useAuth } from "@/hooks/use-auth";
import { unwrap, usePolling } from "@/hooks/use-polling";
import { formatTime } from "@/lib/format";
import { getDeadLetter } from "@/sdk/gen/job-management-api-job-operations/job-management-api-job-operations";
import type { DeadLetter } from "@/sdk/gen/schemas";

/**
 * DeadLetterPage is one dead letter at /deadletters/<seq>, as osapi client
 * job deadletter get prints it, then Raw. The API gives the job of the
 * dead letter from the record that the controller kept, so the page shows
 * it also when the job is gone. The job links to its page while the API
 * gives its job_status. A dead letter does not change, so the page reads
 * it once.
 */
export function DeadLetterPage() {
  const { seq = "" } = useParams();
  const { canCall } = useAuth();
  const dead = usePolling(
    async () =>
      unwrap<DeadLetter>(
        await getDeadLetter(Number(seq)),
        "Failed to fetch the dead letter",
      ),
    [seq],
    { enabled: canCall("GetDeadLetter"), intervalMs: 0 },
  );

  if (!canCall("GetDeadLetter")) {
    return <PermissionDenied title="Dead letter" what="the dead letters" />;
  }

  const dl = dead.data;
  return (
    <DetailPage
      parent={{ label: "Dead letters", to: "/jobs?view=deadletters" }}
      title={dl?.operation?.words || `Dead letter ${seq}`}
      status={dl ? "failed" : undefined}
      subtitle={
        dl && (
          <span className="flex flex-wrap items-center gap-x-2">
            <span className="font-mono text-code">{dl.seq}</span>·
            <Time value={dl.time} />
          </span>
        )
      }
      loading={dead.loading}
      error={dead.error}
      onRetry={dead.refresh}
      raw={dl}
      tabs={
        dl
          ? [
              {
                id: "overview",
                label: "Overview",
                content: <DeadLetterView dl={dl} />,
              },
            ]
          : []
      }
    />
  );
}

/** DeadLetterView is the fields of a dead letter, as the API gives them. */
function DeadLetterView({ dl }: { dl: DeadLetter }) {
  const job = !dl.job_id ? (
    "-"
  ) : dl.job_status ? (
    <Link className="font-mono text-accent-light" to={`/jobs/${dl.job_id}`}>
      {dl.job_id} →
    </Link>
  ) : (
    <span
      className="font-mono"
      title="The job store does not have the job any more"
    >
      {dl.job_id}
    </span>
  );

  return (
    <div className="space-y-3 px-2 py-2">
      <KVList
        pairs={[
          [
            "Operation",
            <span title={dl.operation?.type}>
              {dl.operation?.words || "-"}
            </span>,
          ],
          [
            "Target",
            dl.target ? (
              <Host
                id={dl.target}
                name={dl.target_host}
                to={
                  dl.target_host &&
                  `/agents/${encodeURIComponent(dl.target_host)}`
                }
              />
            ) : (
              "-"
            ),
          ],
          ["Error", dl.error || "-"],
          ["Job", job],
          ["Job status", dl.job_status || "gone"],
          ["Deliveries", String(dl.deliveries)],
          ["Consumer", dl.consumer],
          ["Time", formatTime(dl.time)],
        ]}
      />
    </div>
  );
}
