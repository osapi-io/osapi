import { Badge } from "@/components/ui/badge";
import { useStatus } from "@/hooks/use-status";
import { enumLabel } from "@/lib/format";
import { statusVariant, type Tones } from "@/lib/status";

// The words of the UI that the CLI does not print, such as the state of a
// certificate. Unknown is grey: it is not a problem that a person can fix.
const uiTones: Tones = { valid: "ok", expiring: "warn", expired: "err" };

/**
 * StatusBadge is a status word, capitalized as "Partial failure", in the
 * color of its tone:
 * green for ok, amber for attention, red for wrong, grey for the rest. Each
 * list and each page of one thing shows its status with it.
 */
export function StatusBadge({
  status,
  label,
  title,
}: {
  status: string;
  /** Words in place of the status, such as True, in the tone of status. */
  label?: string;
  title?: string;
}) {
  const statusColor = useStatus();
  const word = status.toLowerCase();
  const own = statusVariant(uiTones, word);
  const variant =
    word === "unknown"
      ? "muted"
      : own !== "muted"
        ? own
        : statusColor.variant(word);
  return (
    <Badge variant={variant} title={title}>
      {label ?? enumLabel(status)}
    </Badge>
  );
}
