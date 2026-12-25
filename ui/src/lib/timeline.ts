import type { TimelineItem } from "@/components/domain/timeline";
import { enumLabel } from "@/lib/format";
import type { AuditEntry, TimelineEvent } from "@/sdk/gen/schemas";

/**
 * auditItem is an entry of the audit log as an event of a timeline: what
 * it did, in the words of the API, who made it, Done or the refusal, and a link to the
 * entry on the Audit page. Its path is in its details.
 */
export function auditItem(e: AuditEntry): TimelineItem {
  const code = e.response_code;
  const request = e.actor === "user";
  return {
    id: e.id,
    at: e.timestamp,
    what: e.what,
    who: request ? e.user : `${e.actor ?? ""} ${e.user}`.trim(),
    // The target of a change with no request, such as nats or api.
    note: request ? undefined : e.target,
    status: code >= 400 ? "error" : "done",
    label:
      code >= 500 ? `Failed ${code}` : code >= 400 ? `Refused ${code}` : "Done",
    link: { label: "audit entry", to: `/audit/${encodeURIComponent(e.id)}` },
    details: e,
  };
}

// The events that the controller writes in the timeline of an agent; the
// agent writes the others.
const controllerEvents = new Set([
  "hostname_changed",
  "enrollment_requested",
  "admitted",
  "rejected",
  "revoked",
  "deleted",
  "refused",
]);

// The names of the events that are not their own name.
const eventLabels: Record<string, string> = {
  hostname_changed: "renamed",
  os_changed: "OS changed",
  address_changed: "address changed",
  labels_changed: "labels changed",
  condition_started: "condition",
  condition_cleared: "condition cleared",
};

/**
 * eventItem is an event of the timeline of an agent as an event of a
 * timeline: the event in words, the system for an event of the controller
 * and else the agent, the message without the name of the event as the
 * note, and Error when it failed.
 */
export function eventItem(ev: TimelineEvent): TimelineItem {
  const text = ev.message ?? "";
  const note = text.startsWith(ev.event)
    ? text.slice(ev.event.length).replace(/^[,:\s]+/, "")
    : text;
  const system = controllerEvents.has(ev.event) || text.endsWith("via API");
  return {
    id: `${ev.timestamp} ${ev.event}`,
    at: ev.timestamp,
    what: enumLabel(eventLabels[ev.event] ?? ev.event),
    who: system ? "system" : `agent ${ev.hostname ?? ""}`.trim(),
    status: ev.error ? "error" : undefined,
    label: ev.error ? "Error" : undefined,
    note: note || undefined,
    error: ev.error,
    details: ev,
  };
}
