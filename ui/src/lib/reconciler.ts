import type { TimelineItem } from "@/components/domain/timeline";
import type { ReconcilerKeyResult } from "@/sdk/gen/schemas";

/** The process of a reconciler, as the UI names it. */
export function processLabel(p: string): string {
  return p === "nats" ? "NATS" : p.charAt(0).toUpperCase() + p.slice(1);
}

/**
 * The page of the agent that a result names: the hostname that key_name has
 * in place of the machine ID at the end of the key, or the hostname of a key
 * such as agents.web-01.
 */
export function keyPath(
  r: Pick<ReconcilerKeyResult, "key" | "key_name">,
): string | undefined {
  // key_name is the key with the hostname in place of its end.
  const host = r.key_name
    ? r.key_name.slice(r.key.search(/[^./:]*$/))
    : r.key.startsWith("agents.")
      ? r.key.slice("agents.".length)
      : undefined;
  return host ? `/agents/${encodeURIComponent(host)}` : undefined;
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
): TimelineItem {
  const o = outcomes[r.outcome] ?? { label: r.outcome, status: r.outcome };
  return {
    id: `${r.key} ${r.host ?? ""}`,
    at: r.time,
    what: "Reconciled",
    who: r.host ? `${reconciler} on ${r.host}` : reconciler,
    status: o.status,
    label: o.label,
    link: {
      label: r.key_name ?? r.key,
      to: keyPath(r),
      title: r.key,
      mono: !r.key_name && /^[0-9a-f]{16,}$/i.test(r.key),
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
