import type { TimelineItem } from "@/components/domain/timeline";
import { enumLabel } from "@/lib/format";
import {
  EventKind,
  type AuditEntry,
  type ComponentEvent,
  type Event,
  type TimelineActor,
} from "@/sdk/gen/schemas";

/**
 * actorWords is who made an event, from its actor, as the By column of the
 * CLI prints it: the kind, then the name, such as join-token t1.
 */
export function actorWords(a?: TimelineActor): string {
  return [a?.kind, a?.name].filter(Boolean).join(" ");
}

/** The link of an audit entry to its page. */
const auditLink = (id: string) => ({
  label: "audit entry",
  to: `/audit/${encodeURIComponent(id)}`,
});

/**
 * auditItem is an entry of the audit log as an event of a timeline: what
 * the API says that it did, who made it, Done or the refusal, and a link
 * to the entry on the Audit page. Its path is in its details.
 */
export function auditItem(e: AuditEntry): TimelineItem {
  const code = e.response_code;
  return {
    id: e.id,
    at: e.timestamp,
    what: e.what,
    who: actorWords({ kind: e.actor ?? "user", name: e.user }),
    // The target of a change with no request, such as nats or api.
    note: e.actor === "user" ? undefined : e.target,
    status: code >= 400 ? "error" : "done",
    label:
      code >= 500 ? `Failed ${code}` : code >= 400 ? `Refused ${code}` : "Done",
    link: auditLink(e.id),
    details: e,
  };
}

/**
 * timelineItem is an event of GET /api/timeline as an event of a timeline,
 * as osapi client timeline list prints it: the message, who made it, the
 * reason as the badge, the host, and a link to the entry of an audit
 * event. A message that is only its reason, such as admitted, is the
 * reason in words, with no badge that says it again.
 */
export function timelineItem(ev: Event): TimelineItem {
  const only = !ev.message || ev.message === ev.reason;
  return {
    // Two results of one reconciler can share the time: the key is in the message.
    id: `${ev.kind} ${ev.object} ${ev.time} ${ev.reason} ${ev.host ?? ""} ${ev.message}`,
    at: ev.time,
    what: only ? enumLabel(ev.reason) : ev.message,
    who: actorWords(ev.actor) || undefined,
    status: only ? undefined : ev.reason,
    link: ev.kind === EventKind.audit ? auditLink(ev.object) : undefined,
    note: ev.host ? `on ${ev.host}` : undefined,
    details: ev,
  };
}

/**
 * componentItem is an event of the timeline of a controller or a NATS
 * server as an event of a timeline, as osapi client health timeline list
 * prints it: the event in words, and its message.
 */
export function componentItem(ev: ComponentEvent): TimelineItem {
  return {
    id: `${ev.time} ${ev.event}`,
    at: ev.time,
    what: enumLabel(ev.event),
    note: ev.message,
    details: ev,
  };
}
