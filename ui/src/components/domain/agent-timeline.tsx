import { useMemo, useState } from "react";
import type { TimelineEvent } from "@/sdk/gen/schemas";
import { Time } from "@/components/ui/time";
import { cn } from "@/lib/cn";

// shown is how many events the page shows before "Show all".
const shown = 8;

// tone is the color of an event's dot: what it means for the agent.
function tone(ev: TimelineEvent): string {
  if (ev.error) return "bg-status-error";
  switch (ev.event) {
    case "started":
    case "admitted":
    case "undrain":
      return "bg-primary";
    case "stopped":
    case "drain":
    case "cordoned":
      return "bg-status-pending";
    case "hostname_changed":
    case "os_changed":
    case "address_changed":
    case "labels_changed":
      return "bg-heading-1";
    case "condition_started":
      return "bg-status-pending";
    case "condition_cleared":
      return "bg-primary";
    case "revoked":
    case "rejected":
    case "refused":
    case "deleted":
      return "bg-status-error";
    default:
      return "bg-status-running";
  }
}

// Row is one line of the rail: an event, or a stop and the start after it,
// folded into one restart.
interface Row {
  ev: TimelineEvent;
  label: string;
}

// rename is the old and new hostname of a hostname_changed message.
const rename = /^hostname changed from (\S+) to (\S+)$/;

// labels are the names of the events that are not their own name.
const labels: Record<string, string> = {
  hostname_changed: "renamed",
  os_changed: "OS changed",
  address_changed: "address changed",
  labels_changed: "labels changed",
  condition_started: "condition",
  condition_cleared: "condition cleared",
};

// rows folds each stop that a start follows within a minute into one
// "restarted" row, and names each event for a person.
function rows(events: TimelineEvent[]): Row[] {
  const out: Row[] = [];
  for (let i = 0; i < events.length; i++) {
    const ev = events[i];
    const next = events[i + 1];
    if (
      ev.event === "started" &&
      next?.event === "stopped" &&
      Date.parse(ev.timestamp) - Date.parse(next.timestamp) < 60_000
    ) {
      out.push({ ev, label: "restarted" });
      i++;
      continue;
    }
    out.push({
      ev,
      label: labels[ev.event] ?? ev.event,
    });
  }
  return out;
}

// by is who made the event, as "by ops@example.com". The agent's own events
// name nobody: the rail is the agent's.
function by(ev: TimelineEvent): string {
  const a = ev.actor;
  if (!a || a.kind === "agent") return "";
  if (a.kind === "join-token") return `by join token ${a.name}`;
  return `by ${a.name || a.kind}`;
}

// detail is the message without the event's own name at its start, as in
// "started, version v1": the event already says it, then who made it. A
// rename is old → new.
function detail(ev: TimelineEvent): string {
  const m = ev.message?.match(rename);
  const text = ev.error || ev.message || "";
  const rest =
    m && !ev.error
      ? `${m[1]} → ${m[2]}`
      : text.startsWith(ev.event)
        ? text.slice(ev.event.length).replace(/^[,:\s]+/, "")
        : text;
  return [rest, by(ev)].filter(Boolean).join(", ");
}

// newestFirst orders by time. The timestamps have fractions of different
// lengths, so their text order is not their time order.
function newestFirst(events: TimelineEvent[]): TimelineEvent[] {
  return [...events].sort(
    (a, b) => Date.parse(b.timestamp) - Date.parse(a.timestamp),
  );
}

interface AgentTimelineProps {
  // events are the timeline of agent get, which the page of the agent reads.
  events: TimelineEvent[];
}

/** The events of an agent, newest first, on a rail. */
export function AgentTimeline({ events }: AgentTimelineProps) {
  const [all, setAll] = useState(false);
  const folded = useMemo(() => rows(newestFirst(events)), [events]);
  const visible = all ? folded : folded.slice(0, shown);

  return (
    <div className="min-w-0">
      {events.length === 0 && <p className="text-text-muted">No events</p>}
      {visible.length > 0 && (
        <ol className="relative ml-1 border-l border-border/60">
          {visible.map(({ ev, label }, i) => (
            <li
              key={`${ev.timestamp}-${ev.event}-${i}`}
              className="relative min-w-0 pb-1.5 pl-3 last:pb-0"
            >
              <span
                className={cn(
                  "absolute -left-[4px] top-[5px] h-[7px] w-[7px] rounded-full",
                  tone(ev),
                )}
              />
              <div className="flex min-w-0 items-baseline gap-2">
                <span
                  className={
                    ev.error
                      ? "text-status-error"
                      : tone(ev) === "bg-heading-1"
                        ? "text-heading-1"
                        : "text-text"
                  }
                >
                  {label}
                </span>
                <span className="ml-auto shrink-0 text-text-muted tabular-nums">
                  <Time value={ev.timestamp} />
                </span>
              </div>
              {detail(ev) && (
                <div
                  className="min-w-0 truncate text-text-muted"
                  title={detail(ev)}
                >
                  {detail(ev)}
                </div>
              )}
            </li>
          ))}
        </ol>
      )}
      {folded.length > shown && (
        <button
          type="button"
          className="mt-1 text-text-muted underline-offset-2 hover:text-text hover:underline"
          onClick={() => setAll(!all)}
        >
          {all ? "Show fewer" : `Show all ${folded.length}`}
        </button>
      )}
    </div>
  );
}
