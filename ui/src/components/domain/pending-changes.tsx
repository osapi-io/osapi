import { useEffect, useState } from "react";
import { Badge } from "@/components/ui/badge";
import { Modal } from "@/components/ui/modal";
import { SectionLabel } from "@/components/ui/section-label";
import { unwrap } from "@/hooks/use-polling";
import {
  getNodePending,
  getNodePendingByKey,
} from "@/sdk/gen/pending-api-pending-operations/pending-api-pending-operations";
import type {
  PendingCollectionResponse,
  PendingDetail,
  PendingEntry,
} from "@/sdk/gen/schemas";
import { formatLeft } from "@/lib/format";

// useNow is the time, again each second, for a countdown.
function useNow(): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(id);
  }, []);
  return now;
}

// PendingBadge says that a host has changes that wait for the controller's
// confirm, with their count, which the agent gives in its heartbeat. It
// opens the list, which it reads from the host. No count is an agent that
// could not read its changes, as the CLI prints unknown.
export function PendingBadge({
  hostname,
  count,
}: {
  hostname: string;
  count?: number | null;
}) {
  const [open, setOpen] = useState(false);
  if (count == null)
    return (
      <Badge
        variant="muted"
        title="The agent could not read its changes that wait for the controller's confirm"
      >
        pending unknown
      </Badge>
    );
  if (!count) return null;
  return (
    <>
      <button
        type="button"
        onClick={() => setOpen(true)}
        title="Changes that wait for the controller's confirm"
      >
        <Badge variant="pending">{count} pending</Badge>
      </button>
      <Modal
        open={open}
        onClose={() => setOpen(false)}
        title={`Pending changes on ${hostname}`}
        className="max-h-[85vh] max-w-3xl overflow-y-auto"
      >
        <HostPending hostname={hostname} />
      </Modal>
    </>
  );
}

// HostPending is the pending changes of a host, which it reads when it
// opens.
function HostPending({ hostname }: { hostname: string }) {
  const now = useNow();
  const [changes, setChanges] = useState<PendingEntry[] | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    getNodePending(hostname)
      .then((res) =>
        // A host with none answers a row with no job.
        setChanges(
          unwrap<PendingCollectionResponse>(
            res,
            "Failed to fetch the pending changes",
          ).results.filter((r) => !!r.job),
        ),
      )
      .catch((err: Error) => setError(err.message));
  }, [hostname]);
  if (error) return <p className="text-xs text-status-error">{error}</p>;
  if (!changes) return <p className="text-xs text-text-muted">Loading</p>;
  return <PendingList hostname={hostname} changes={changes} now={now} />;
}

// PendingList is each pending change of a host, as osapi client node pending
// list prints it. A change opens what its rescue does.
export function PendingList({
  hostname,
  changes,
  now,
}: {
  hostname: string;
  changes: PendingEntry[];
  now: number;
}) {
  const [detail, setDetail] = useState<PendingDetail | null>(null);
  const [error, setError] = useState("");
  const show = async (job: string) => {
    setError("");
    const res = await getNodePendingByKey(hostname, job);
    if (res.status === 200 && res.data.results.length > 0) {
      setDetail(res.data.results[0]);
    } else {
      setError("The change is no longer pending: its job has the result.");
    }
  };
  return (
    <div className="space-y-4 text-xs">
      <p className="text-text-muted">
        Each change waits for the controller's confirm. The rescue on the host
        rolls it back at its time, and its job fails.
      </p>
      <table className="w-full text-left">
        <thead className="text-text-muted">
          <tr>
            <th className="py-1">Change</th>
            <th>Behavior</th>
            <th>Rescue in</th>
            <th>Job</th>
          </tr>
        </thead>
        <tbody>
          {changes.map((c) => (
            <tr key={c.job} className="border-t border-border">
              <td className="py-1">
                <button
                  type="button"
                  className="text-left underline decoration-dotted underline-offset-2"
                  onClick={() => c.job && show(c.job)}
                >
                  {c.summary}
                </button>
              </td>
              <td>{c.behavior}</td>
              <td className="text-status-pending">
                {formatLeft(c.rescue_at, now)}
              </td>
              <td className="font-mono">{c.job}</td>
            </tr>
          ))}
        </tbody>
      </table>
      {error && <p className="text-status-error">{error}</p>}
      {detail && (
        <div>
          <SectionLabel>What the rescue does</SectionLabel>
          <p className="text-text-muted">
            Started {detail.started}, rescue at {detail.rescue_at}.
          </p>
          <ol className="mt-1 list-decimal space-y-0.5 pl-4 text-text">
            {(detail.rescue ?? []).map((step) => (
              <li key={step}>{step}</li>
            ))}
          </ol>
        </div>
      )}
    </div>
  );
}
