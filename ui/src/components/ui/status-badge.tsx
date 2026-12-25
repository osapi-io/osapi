import { Badge } from "@/components/ui/badge";
import { useStatus } from "@/hooks/use-status";
import { enumLabel } from "@/lib/format";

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
  // Unknown is grey: it is not a problem that a person can fix.
  const variant = word === "unknown" ? "muted" : statusColor.variant(word);
  return (
    <Badge variant={variant} title={title}>
      {label ?? enumLabel(status)}
    </Badge>
  );
}
