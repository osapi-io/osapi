import { Badge } from "@/components/ui/badge";
import type { ComponentEntry, PKITLSSection } from "@/sdk/gen/schemas";
import type { FIPSFields } from "@/components/domain/fips-badge";
import { TLSSummary } from "@/components/domain/tls-section";
import { useStatus } from "@/hooks/use-status";
import { formatBytes, formatUptime, shortVersion } from "@/lib/format";

// RegistryHeader is one row of osapi client health status's component
// table: hostname, status, conditions, age, CPU, memory and version, in that
// order.
export function RegistryHeader({
  entry,
  reference,
  tls,
  full,
}: {
  entry?: ComponentEntry;
  // reference is the controller's version, which the page header shows.
  reference?: string;
  // tls is the component's TLS section, which its summary opens.
  tls?: PKITLSSection;
  // full shows the whole version, as Show details asks.
  full?: boolean;
}) {
  const statusColor = useStatus();
  if (!entry) return null;
  return (
    <div className="border-b border-border/30 px-3 py-2 text-body">
      {/* The hostname is never cut: the values after it wrap to a second
          line when the card is narrow. */}
      <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5">
        {entry.hostname && (
          <span
            className="whitespace-nowrap font-medium text-text"
            title={entry.hostname}
          >
            {entry.hostname}
          </span>
        )}
        {entry.status && (
          <Badge variant={statusColor.variant(entry.status)}>
            {entry.status}
          </Badge>
        )}
        {entry.conditions && entry.conditions.length > 0 && (
          <span className="text-status-pending">
            {entry.conditions.join(", ")}
          </span>
        )}
        <div className="ml-auto flex items-center gap-3 whitespace-nowrap text-text-muted">
          {entry.age && <span>age {formatUptime(entry.age)}</span>}
          {entry.cpu_percent != null && (
            <span>{entry.cpu_percent.toFixed(1)}%</span>
          )}
          {entry.mem_bytes != null && (
            <span>{formatBytes(entry.mem_bytes)}</span>
          )}
        </div>
      </div>
      {/* The version only when it is not the one in the page header: a
          mismatch is what a reader compares for. Short, with the full one
          on hover. */}
      {entry.version && entry.version !== reference && (
        <p
          className="mt-0.5 font-mono text-small text-status-pending"
          title={entry.version}
        >
          {full ? entry.version : shortVersion(entry.version)}
        </p>
      )}
      {/* The FIPS mode, with each gap in its tooltip, then the
          certificate, which opens the TLS section. */}
      {entry.fips && <FIPSLine process={entry} />}
      {tls && <TLSSummary section={tls} />}
    </div>
  );
}

// FIPSLine is the FIPS verdict of a process: muted when fips_approved,
// pending otherwise, with each gap in its title.
export function FIPSLine({ process: p }: { process: FIPSFields }) {
  return (
    <p
      className={`mt-0.5 text-small ${p.fips_approved ? "text-text-muted" : "text-status-pending"}`}
      title={p.crypto?.gaps?.join("\n")}
    >
      FIPS {p.fips}
    </p>
  );
}
