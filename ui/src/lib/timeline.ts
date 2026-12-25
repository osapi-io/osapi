import type { TimelineItem } from "@/components/domain/timeline";
import { enumLabel } from "@/lib/format";
import {
  EventKind,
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

/** The link of an event to the page of its thing, when it has one. */
function linkOf(ev: Event): TimelineItem["link"] {
  if (ev.kind === EventKind.audit) return auditLink(ev.object);
  // The agent that the key of a reconciler names.
  if (ev.agent)
    return { label: "agent", to: `/agents/${encodeURIComponent(ev.agent)}` };
  return undefined;
}

/**
 * timelineItem is an event of GET /api/timeline as an event of a timeline,
 * as osapi client timeline list prints it: the message, who made it, the
 * reason as the badge, the host, and a link to the entry of an audit
 * event or to the agent that the key of a reconciler names. A message that
 * is only its reason, such as admitted, is the reason in words, with no
 * badge that says it again.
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
    link: linkOf(ev),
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
