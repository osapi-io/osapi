import { useState } from "react";
import { Chip } from "@/components/ui/chip";
import { RawView } from "@/components/ui/raw-view";
import { StatusBadge } from "@/components/ui/status-badge";
import { Text } from "@/components/ui/text";
import { TextLink } from "@/components/ui/text-link";
import { Time } from "@/components/ui/time";
import { useAuditTimeline } from "@/hooks/use-audit-timeline";
import { useStatus } from "@/hooks/use-status";
import { cn } from "@/lib/cn";
import type { AuditEntry } from "@/sdk/gen/schemas";

/**
 * TimelineItem is one event of a timeline, from any source: an event of the
 * thing, an entry of the audit log, or a record of the thing, such as the
 * result of a key of a reconciler. lib/timeline.ts makes them.
 */
export interface TimelineItem {
  /** Unique in its source, such as the ID of an audit entry. */
  id: string;
  /** When it happened, in RFC 3339. */
  at: string;
  /** What happened, in plain words, such as Paused. */
  what: string;
  /** Who or what did it: a person or a token, the system, an agent. */
  who?: string;
  /** The result, as a status word in the tone of StatusBadge. */
  status?: string;
  /** The words of the badge in place of the status, such as Requeued. */
  label?: string;
  /**
   * The related thing, and its page of the app when it has one. mono is
   * for an ID, such as a machine ID: a name is in the font of the text.
   */
  link?: { label: string; to?: string; title?: string; mono?: boolean };
  /** More about it, after the related thing, such as the version. */
  note?: string;
  /** The error of it, in red. */
  error?: string;
  /** The fields of the record, behind Details. */
  details?: unknown;
}

interface TimelineProps {
  /** The events from the records of the thing. */
  items: TimelineItem[];
  /**
   * The text of the path of the writes to the thing, such as
   * /api/reconciler/cluster/, or of their operation, such as cert.: the
   * audit entries that match one are the events of what people and osapi
   * did, for a role that may read the audit log.
   */
  auditPath?: string | string[];
  /** Keeps only the audit entries of the thing, such as of its target. */
  auditKeep?: (e: AuditEntry) => boolean;
  /** What the events are, under the filter. */
  caption?: string;
  /** What the timeline says when it has no event. */
  empty?: string;
}

/**
 * Timeline is what happened to one thing, newest first, as the
 * page of each thing shows it. An event has the time, what happened and who
 * did it, the result, the related thing, a note, the error and the fields
 * of the record. Problems only shows the events with an error, or with a result in
 * the red tone.
 */
export function Timeline({
  items,
  auditPath,
  auditKeep,
  caption,
  empty = "No events yet",
}: TimelineProps) {
  const statusColor = useStatus();
  const people = useAuditTimeline(
    auditPath ?? [],
    auditPath !== undefined,
    auditKeep,
  );
  const [problemsOnly, setProblemsOnly] = useState(false);
  const [open, setOpen] = useState<ReadonlySet<string>>(new Set());

  const problem = (a: TimelineItem) =>
    !!a.error || statusColor.variant(a.status) === "error";
  const all = [...items, ...people.items].sort(
    (a, b) => Date.parse(b.at) - Date.parse(a.at),
  );
  const problems = all.filter(problem).length;
  const shown = problemsOnly ? all.filter(problem) : all;
  const toggle = (id: string) => {
    const next = new Set(open);
    if (!next.delete(id)) next.add(id);
    setOpen(next);
  };

  return (
    <div className="min-w-0 space-y-3">
      {people.error && (
        <Text variant="muted" as="p">
          The actions of people are not shown: {people.error}
        </Text>
      )}
      {all.length === 0 ? (
        <Text variant="muted">{empty}</Text>
      ) : (
        <>
          <div className="space-y-1">
            <Chip
              active={problemsOnly}
              count={problems}
              onClick={() => setProblemsOnly(!problemsOnly)}
            >
              Problems only
            </Chip>
            {caption && (
              <Text variant="muted" size="small" as="p">
                {caption}
              </Text>
            )}
          </div>
          {shown.length === 0 && <Text variant="muted">No problems</Text>}
          <ol className="relative ml-1 border-l border-border/60">
            {shown.map((a, i) => (
              <EventRow
                key={`${a.id} ${i}`}
                a={a}
                tone={problem(a) ? "error" : statusColor.variant(a.status)}
                open={open.has(a.id)}
                onToggle={() => toggle(a.id)}
              />
            ))}
          </ol>
        </>
      )}
    </div>
  );
}

const dots: Record<string, string> = {
  error: "bg-status-error",
  pending: "bg-status-pending",
  ready: "bg-primary",
};

/** One event: the time in a column of its own, then the rest. */
function EventRow({
  a,
  tone,
  open,
  onToggle,
}: {
  a: TimelineItem;
  tone: string;
  open: boolean;
  onToggle: () => void;
}) {
  return (
    <li className="relative grid min-w-0 grid-cols-[6rem_minmax(0,1fr)] gap-x-2 pb-2 pl-3 last:pb-0">
      <span
        className={cn(
          "absolute -left-[4px] top-[7px] h-[7px] w-[7px] rounded-full",
          dots[tone] ?? "bg-heading-1",
        )}
      />
      <span className="whitespace-nowrap text-text-muted tabular-nums">
        <Time value={a.at} />
      </span>
      <div className="flex min-w-0 flex-wrap items-baseline gap-x-2">
        <span>{a.what}</span>
        {a.who && <span className="text-text-muted">by {a.who}</span>}
        {a.status && <StatusBadge status={a.status} label={a.label} />}
        {a.link?.to ? (
          <TextLink to={a.link.to} arrow={false}>
            <span
              className={a.link.mono ? "font-mono" : undefined}
              title={a.link.title}
            >
              {a.link.label}
            </span>
          </TextLink>
        ) : (
          a.link && (
            <Text
              variant={a.link.mono ? "mono" : "default"}
              title={a.link.title}
            >
              {a.link.label}
            </Text>
          )
        )}
        {a.note && <span className="text-text-muted">{a.note}</span>}
        {a.details !== undefined && (
          <button
            type="button"
            aria-expanded={open}
            className="text-small text-text-muted underline-offset-2 hover:text-text hover:underline"
            onClick={onToggle}
          >
            Details
          </button>
        )}
      </div>
      {a.error && (
        <Text
          variant="error"
          as="p"
          truncate
          className="col-start-2"
          title={a.error}
        >
          {a.error}
        </Text>
      )}
      {open && (
        <div className="col-start-2 mt-1">
          <RawView value={a.details} />
        </div>
      )}
    </li>
  );
}
