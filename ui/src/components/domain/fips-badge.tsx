import { useId } from "react";
import { Badge } from "@/components/ui/badge";
import type { ComponentEntry } from "@/sdk/gen/schemas";

/** The FIPS fields of a process, which an agent and a component both have. */
export type FIPSFields = Pick<
  ComponentEntry,
  "fips" | "fips_mode" | "fips_approved" | "crypto"
>;

/**
 * FIPSBadge is the FIPS 140-3 mode of a process, from its fips_mode: green
 * when fips_approved, grey otherwise. Each gap of its crypto report is in
 * the tooltip, and is the description for a screen reader.
 */
export function FIPSBadge({ process: p }: { process: FIPSFields }) {
  const id = useId();
  if (!p.fips_mode) return <span className="text-text-muted">-</span>;
  const why = p.crypto?.gaps?.length ? p.crypto.gaps.join("\n") : p.fips;
  return (
    <>
      <Badge
        variant={p.fips_approved ? "ready" : "muted"}
        title={why}
        aria-describedby={id}
        className="whitespace-nowrap"
      >
        FIPS {p.fips_mode}
      </Badge>
      <span id={id} className="sr-only">
        {why}
      </span>
    </>
  );
}
