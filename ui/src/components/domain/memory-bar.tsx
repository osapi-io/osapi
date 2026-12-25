import { formatBytes } from "@/lib/format";
import type { MemoryResponse } from "@/sdk/gen/schemas";

/**
 * MemoryBar is the memory in use of a host on one line, such as 644.1 MB of
 * 1.9 GB, with a small bar; the free memory is in the tooltip.
 */
export function MemoryBar({ memory }: { memory?: MemoryResponse }) {
  if (!memory?.total) return <span className="text-text-muted">-</span>;
  const used = memory.used > 0 ? memory.used : memory.total - memory.free;
  const pct = Math.round((used / memory.total) * 100);
  return (
    <span
      className="inline-flex items-center gap-2 whitespace-nowrap"
      title={`${formatBytes(memory.free)} free, ${pct}% in use`}
    >
      {formatBytes(used)} of {formatBytes(memory.total)}
      <span
        aria-hidden
        className="h-1.5 w-12 shrink-0 overflow-hidden rounded-full bg-white/10"
      >
        <span
          className="block h-full bg-text-muted"
          style={{ width: `${pct}%` }}
        />
      </span>
    </span>
  );
}
