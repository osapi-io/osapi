import type { TimelineItem } from "@/components/domain/timeline";
import { hostnameOf, type Hostnames } from "@/hooks/use-hostnames";
import type { ReconcilerKeyResult } from "@/sdk/gen/schemas";

/** Where a reconciler runs: on each of its processes, or on the leader. */
export function runsOn(r: {
  mode: string;
  process: string;
  leader?: string;
}): string {
  return r.mode === "each"
    ? `each ${r.process}`
    : `leader: ${r.leader || "none"}`;
}

/** The status of a reconciler: paused, error when a key failed, or healthy. */
export function reconcilerStatus(r: {
  paused: boolean;
  last_error?: string;
}): "paused" | "error" | "healthy" {
  return r.paused ? "paused" : r.last_error ? "error" : "healthy";
}

/** The process of a reconciler, as the UI names it. */
export function processLabel(p: string): string {
  return p === "nats" ? "NATS" : p.charAt(0).toUpperCase() + p.slice(1);
}

/** The page of the agent that a key names, such as agents.web-01. */
export function keyPath(key: string, names: Hostnames): string | undefined {
  const agent = key.startsWith("agents.") ? key.slice("agents.".length) : "";
  const host =
    names.get(agent) ??
    names.get(key.slice(key.lastIndexOf(".") + 1)) ??
    (agent || undefined);
  return host === undefined ? undefined : `/agents/${encodeURIComponent(host)}`;
}

// The badge of each outcome: its word, and the status whose tone it takes. A
// requeue runs again soon, so it is amber as pending is.
const outcomes: Record<string, { label: string; status: string }> = {
  done: { label: "Done", status: "done" },
  requeue: { label: "Requeued", status: "pending" },
  error: { label: "Error", status: "error" },
  ended: { label: "Ended", status: "ended" },
};

/**
 * reconcilerItem is the last reconcile of one key as an event of a
 * timeline: the reconciler and the host that ran it, the outcome, the key,
 * with a link to the page of the agent that it names, and the note, the
 * revision and the retries. A key that is no hostname, such as a machine
 * ID that no agent has, is an ID, in monospace.
 */
export function reconcilerItem(
  r: ReconcilerKeyResult,
  reconciler: string,
  names: Hostnames,
): TimelineItem {
  const o = outcomes[r.outcome] ?? { label: r.outcome, status: r.outcome };
  const host = hostnameOf(names, r.key);
  return {
    id: `${r.key} ${r.host ?? ""}`,
    at: r.time,
    what: "Reconciled",
    who: r.host ? `${reconciler} on ${r.host}` : reconciler,
    status: o.status,
    label: o.label,
    link: {
      label: host ?? r.key,
      to: keyPath(r.key, names),
      title: r.key,
      mono: host === undefined && /^[0-9a-f]{16,}$/i.test(r.key),
    },
    note:
      [
        r.note,
        r.revision ? `revision ${r.revision}` : "",
        r.retries
          ? `${r.retries} ${r.retries === 1 ? "retry" : "retries"}`
          : "",
      ]
        .filter(Boolean)
        .join(" · ") || undefined,
    error: r.error,
    details: r,
  };
}
