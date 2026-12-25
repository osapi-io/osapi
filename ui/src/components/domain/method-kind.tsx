import { cn } from "@/lib/cn";
import { methodKindLabels, type MethodKind } from "@/lib/catalog";

// The logo's colors, not the status colors: green, amber and red mean a
// status, and a write is not a warning.
const tones: Record<MethodKind, string> = {
  read: "border-text-muted/40 text-text-muted",
  write: "border-accent-light/60 text-accent-light",
  action: "border-heading-2/60 text-heading-2",
};

const letters: Record<MethodKind, string> = {
  read: "R",
  write: "W",
  action: "A",
};

/** What each kind does to a host: the tooltip of its mark. */
const kindMeanings: Record<MethodKind, string> = {
  read: "Read: changes nothing on the host",
  write: "Write: changes what the host is configured to be",
  action: "Action: makes something happen, such as a restart",
};

/**
 * KindMark marks a method as a read (R), a write (W) or an action (A): what
 * it does to a host. A locked mark is faint, for a method that the viewer's
 * role cannot run.
 */
export function KindMark({
  kind,
  locked,
  title,
  className,
}: {
  kind: MethodKind;
  locked?: boolean;
  /** The tooltip, such as the method's name; the kind's meaning when not given. */
  title?: string;
  className?: string;
}) {
  return (
    <span
      role="img"
      aria-label={title ?? methodKindLabels[kind]}
      title={title ?? kindMeanings[kind]}
      className={cn(
        "inline-grid h-5 w-5 shrink-0 place-items-center rounded-[3px] border font-mono text-small font-bold leading-none",
        tones[kind],
        locked && "opacity-30",
        className,
      )}
    >
      {letters[kind]}
    </span>
  );
}

/** KindLabel is a mark with its word, R Read, and its meaning as a tooltip. */
export function KindLabel({ kind }: { kind: MethodKind }) {
  return (
    <span
      className="inline-flex items-center gap-1.5 text-small text-text-muted"
      title={kindMeanings[kind]}
    >
      <KindMark kind={kind} title={kindMeanings[kind]} />
      {methodKindLabels[kind]}
    </span>
  );
}

/** KindLegend tells what R, W and A mean, on each page that shows them. */
export function KindLegend() {
  return (
    <div className="flex items-center gap-4">
      <KindLabel kind="read" />
      <KindLabel kind="write" />
      <KindLabel kind="action" />
    </div>
  );
}
