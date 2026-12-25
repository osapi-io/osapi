import type { TimelineItem } from "@/components/domain/timeline";
import { enumLabel } from "@/lib/format";
import type { AuditEntry, TimelineEvent } from "@/sdk/gen/schemas";

/** An operation ID in words: Pause reconciler for PauseReconciler. */
export function operationSentence(id: string): string {
  return enumLabel(id.replace(/(?<=[a-z0-9])(?=[A-Z])/g, " ").toLowerCase());
}

// What a write did, by the last part of its path, such as
// /api/reconciler/cluster/pause.
const verbs: Record<string, string> = {
  run: "Ran it now",
  pause: "Paused",
  resume: "Resumed",
  admit: "Admitted",
  reject: "Rejected",
  revoke: "Revoked",
  drain: "Drained",
  undrain: "Undrained",
  retry: "Retried",
};

// What a write did whose last part is a thing, not a verb, by its last two
// parts, such as POST /api/pki/nats.
const writes: Record<string, string> = {
  "pki/key": "Started the rotation of the key",
  "pki/nats": "Started the rotation of the certificate",
};

// What osapi did with no request, by the action of the entry.
const actions: Record<string, string> = {
  "cert.create": "Made a certificate",
  "cert.switch": "Switched the certificate",
  "cert.rotate": "Rotated the certificate",
  "key.create": "Made a key",
  "key.rotate": "Rotated the key",
};

/**
 * What a request did, in plain words, from its method and its path; for a
 * change with no request, from its action, such as cert.create.
 */
export function requestWords(e: AuditEntry): string {
  if (!e.path && e.operation_id) {
    return (
      actions[e.operation_id] ?? enumLabel(e.operation_id.replaceAll(".", " "))
    );
  }
  const parts = e.path.split("?")[0].split("/").filter(Boolean);
  const last = parts.at(-1) ?? "";
  if (verbs[last]) return verbs[last];
  if (e.method === "POST" && writes[parts.slice(-2).join("/")]) {
    return writes[parts.slice(-2).join("/")];
  }
  if (e.method === "DELETE") return "Deleted";
  if (e.operation_id) return operationSentence(e.operation_id);
  return e.method === "PUT" || e.method === "PATCH" ? "Updated" : "Changed";
}

/**
 * auditItem is an entry of the audit log as an event of a timeline: what
 * the request did, who made it, Done or the refusal, and a link to the
 * entry on the Audit page. Its path is in its details.
 */
export function auditItem(e: AuditEntry): TimelineItem {
  const code = e.response_code;
  const request = e.actor === "user";
  return {
    id: e.id,
    at: e.timestamp,
    what: requestWords(e),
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
