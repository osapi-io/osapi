import { useEffect, useState } from "react";
import { Badge } from "@/components/ui/badge";
import { Modal } from "@/components/ui/modal";
import { SectionLabel } from "@/components/ui/section-label";
import { getNodePendingByKey } from "@/sdk/gen/pending-api-pending-operations/pending-api-pending-operations";
import type { PendingDetail, PendingEntry } from "@/sdk/gen/schemas";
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

// first is the change whose rescue comes first.
function first(changes: PendingEntry[]): PendingEntry {
  return [...changes].sort((a, b) =>
    (a.rescue_at ?? "").localeCompare(b.rescue_at ?? ""),
  )[0];
}

// PendingBadge says that a host has changes that wait for the controller's
// confirm, with the time until the first rescue. It opens the list.
export function PendingBadge({
  hostname,
  changes,
}: {
  hostname: string;
  changes: PendingEntry[];
}) {
  const [open, setOpen] = useState(false);
  const now = useNow();
  if (changes.length === 0) return null;
  return (
    <>
      <button
        type="button"
        onClick={() => setOpen(true)}
        title="Changes that wait for the controller's confirm"
      >
        <Badge variant="pending">
          pending {formatLeft(first(changes).rescue_at, now)}
        </Badge>
      </button>
      <Modal
        open={open}
        onClose={() => setOpen(false)}
        className="max-h-[85vh] max-w-3xl overflow-y-auto"
      >
        <PendingList hostname={hostname} changes={changes} now={now} />
      </Modal>
    </>
  );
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
      <div>
        <h2 className="text-sm font-medium text-text">
          Pending changes on {hostname}
        </h2>
        <p className="mt-1 text-text-muted">
          Each change waits for the controller's confirm. The rescue on the host
          rolls it back at its time, and its job fails.
        </p>
      </div>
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
