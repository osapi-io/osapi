import type {
  HostLimits,
  HostPressure,
  LimitDirective,
} from "@/sdk/gen/schemas";
import { DataTable } from "@/components/ui/data-table";
import { KVList } from "@/components/ui/kv-list";
import { SectionLabel } from "@/components/ui/section-label";
import { formatBytes } from "@/lib/format";

const dash = <span className="text-text-muted">-</span>;

/**
 * LimitsSection is `limits` of osapi client agent get: the directives of
 * each component on the host, with `no_effect` in amber, then the use of
 * osapi.slice and the pressure of the host. The API computes each value,
 * so the page shows the same rows as the CLI. A host where the limits do
 * not apply, such as macOS, shows the reason of the API, not a table. A
 * systemd host with no cgroup facts shows the reason above the table.
 */
export function LimitsSection({ limits }: { limits: HostLimits }) {
  if (!limits.applies) {
    return (
      <section>
        <SectionLabel>Limits</SectionLabel>
        <p className="text-text-muted">{limits.reason}</p>
      </section>
    );
  }
  const slice = limits.slice;
  return (
    <section className="space-y-3">
      <SectionLabel>Limits</SectionLabel>
      {limits.reason && <p className="text-text-muted">{limits.reason}</p>}
      <KVList
        pairs={[
          ["cgroup version", limits.cgroup_version],
          ["systemd version", limits.systemd_version],
        ]}
      />
      <DataTable<LimitDirective>
        rows={limits.directives ?? []}
        getRowKey={(d) => `${d.unit}/${d.directive}`}
        empty="No map of resources sets a directive."
        columns={[
          { header: "Component", cell: (d) => d.component },
          {
            header: "Unit",
            cell: (d) => <span className="font-mono">{d.unit}</span>,
          },
          { header: "Directive", cell: (d) => d.directive },
          { header: "Set", cell: (d) => d.set },
          { header: "Read", cell: (d) => d.read || dash },
          {
            header: "Differs",
            cell: (d) =>
              d.differs ? (
                <span className="text-status-pending">{d.differs}</span>
              ) : (
                dash
              ),
          },
          {
            header: "No effect",
            cell: (d) =>
              d.no_effect ? (
                <span className="text-status-pending">{d.no_effect}</span>
              ) : (
                dash
              ),
          },
        ]}
      />
      {slice && (
        <KVList
          pairs={[
            ["Slice", slice.name],
            [
              "Memory",
              slice.memory_current !== undefined &&
                formatBytes(slice.memory_current),
            ],
            [
              "Memory peak",
              slice.memory_peak !== undefined && formatBytes(slice.memory_peak),
            ],
            ["CPU seconds", slice.cpu_seconds?.toFixed(2)],
            ["IO read", formatBytes(slice.io_read_bytes)],
            ["IO write", formatBytes(slice.io_write_bytes)],
          ]}
        />
      )}
      {limits.pressure?.length ? (
        <DataTable<HostPressure>
          rows={limits.pressure}
          getRowKey={(p) => p.resource}
          columns={[
            { header: "Resource", cell: (p) => p.resource },
            { header: "Some 10s", cell: (p) => p.some_avg10.toFixed(2) },
            { header: "Some 60s", cell: (p) => p.some_avg60.toFixed(2) },
            {
              header: "Full 60s",
              cell: (p) => p.full_avg60?.toFixed(2) ?? dash,
            },
          ]}
        />
      ) : null}
    </section>
  );
}
