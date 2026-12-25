import { useId } from "react";
import { Badge } from "@/components/ui/badge";

/**
 * FIPSBadge is the FIPS 140-3 mode of a process, from its fips field such
 * as "off · 1 TLS listener not approved": grey when off, green when on or
 * only. Each gap of its crypto report is in the tooltip, and is the
 * description for a screen reader.
 */
export function FIPSBadge({ fips, gaps }: { fips?: string; gaps?: string[] }) {
  const id = useId();
  if (!fips) return <span className="text-text-muted">-</span>;
  const mode = fips.split(" · ")[0];
  const why = gaps?.length ? gaps.join("\n") : fips;
  return (
    <>
      <Badge
        variant={mode === "off" ? "muted" : "ready"}
        title={why}
        aria-describedby={id}
        className="whitespace-nowrap"
      >
        FIPS {mode}
      </Badge>
      <span id={id} className="sr-only">
        {why}
      </span>
    </>
  );
}
