import { DataTable } from "@/components/ui/data-table";
import { Text } from "@/components/ui/text";
import { Time } from "@/components/ui/time";
import type { Extension } from "@/sdk/gen/schemas";

const dash = <span className="text-text-muted">-</span>;

/**
 * ExtensionTable is the extensions of one binary, as osapi client agent get
 * prints them: the gohai collectors and the osapi parts in one table, each
 * with its kind, its module and its version, what the Go checksum database
 * says of its hash, how it differs from the extensions of the controller, in
 * the words of the API, and its entry on the deny list.
 */
export function ExtensionTable({ rows }: { rows: Extension[] }) {
  return (
    <DataTable<Extension>
      rows={rows}
      getRowKey={(e) => `${e.name}@${e.module_version}`}
      empty="The binary has no extension."
      columns={[
        { header: "Name", cell: (e) => <Text variant="mono">{e.name}</Text> },
        { header: "Kind", cell: (e) => e.kind },
        {
          header: "Module",
          cell: (e) =>
            e.module ? <Text variant="mono">{e.module}</Text> : dash,
        },
        { header: "Module version", cell: (e) => e.module_version || dash },
        {
          header: "Sum status",
          cell: (e) =>
            e.sum_status ? <span title={e.sum}>{e.sum_status}</span> : dash,
        },
        {
          header: "Differs",
          cell: (e) =>
            e.differs ? (
              <span className="text-status-pending">{e.differs}</span>
            ) : (
              dash
            ),
        },
        {
          header: "Disabled",
          cell: (e) =>
            e.disabled ? (
              <span className="text-small text-status-pending">
                {e.disabled.version || "each version"} by {e.disabled.by},{" "}
                <Time value={e.disabled.at} />: {e.disabled.reason}
              </span>
            ) : (
              dash
            ),
        },
      ]}
    />
  );
}
