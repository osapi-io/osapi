import { KeyValue } from "@/components/ui/key-value";
import { HostGroupHeader } from "@/components/domain/host-group-header";
import { type CatalogColumn, type CatalogMethod } from "@/lib/catalog";
import { ResultShell, HostError } from "@/components/domain/result-shell";
import { ListSearchBar } from "@/components/domain/list-search";
import { useListSearch } from "@/hooks/use-list-search";
import {
  cellHasValue,
  countOf,
  formatCell,
  matches,
  rowText,
} from "@/lib/result-format";
import { RowStatus } from "@/sdk/gen/schemas";
import { Text } from "@/components/ui/text";

/** The most items that a host sends of a list, as the API takes a limit. */
const maxLimit = 1000;

/** The fields of an object or a list item, as label and value pairs. */
export function Pairs({
  cols,
  item,
  strongFirst,
}: {
  cols: readonly CatalogColumn[];
  item: Record<string, unknown>;
  strongFirst?: boolean;
}) {
  return (
    <>
      {cols
        .filter(
          (c) => c.kind !== "list" && (cellHasValue(item[c.name]) || c.none),
        )
        .map((c, j) => (
          <KeyValue
            key={c.name}
            label={c.label.toLowerCase()}
            value={formatCell(c, item[c.name])}
            variant={strongFirst && j === 0 ? "strong" : undefined}
          />
        ))}
    </>
  );
}

/**
 * The result of a method of a behavior: the rows that its method answers, one per
 * item, grouped by host, with a column for each field of the output. A host
 * that failed or was skipped is a header without rows. A write or an action
 * shows its fields too, such as the packets and the round-trip times of a
 * ping, as the CLI prints them: only changed is in the header, not in a row.
 */
export function GenericRowsResult({
  data,
  def,
  noun,
}: {
  data: Record<string, unknown>;
  def: CatalogMethod;
  /** What the rows are, as the summary line names them: dns get. */
  noun: string;
}) {
  const { search, setSearch } = useListSearch();
  type Row = Record<string, unknown> & {
    hostname: string;
    status?: RowStatus;
    error?: string;
  };
  const rows = (Array.isArray(data.results) ? data.results : []) as Row[];
  const shown = def.columns.filter((c) => c.name !== "changed");
  const hosts: {
    hostname: string;
    status?: RowStatus;
    error?: string;
    changed: boolean;
    truncated: boolean;
    rows: Row[];
  }[] = [];
  for (const row of rows) {
    let host = hosts.find((h) => h.hostname === row.hostname);
    if (!host) {
      host = {
        hostname: row.hostname,
        status: row.status,
        error: row.error,
        changed: false,
        truncated: false,
        rows: [],
      };
      hosts.push(host);
    }
    // A write that answers only changed has no row: its host keeps changed.
    host.changed ||= row.changed === true;
    // A host that cut its list says so on each of its rows.
    host.truncated ||= row.truncated === true;
    // A row whose only values are none texts is a row, as the CLI prints it.
    if (shown.some((c) => cellHasValue(row[c.name]) || c.none))
      host.rows.push(row);
  }
  const total = hosts.reduce((n, h) => n + h.rows.length, 0);
  // The line of the CLI under the rows of a host that cut its list.
  const more = def.fields.some((f) => f.name === "match")
    ? `it has more items: give a --match, or a --limit up to ${maxLimit}`
    : `it has more items: give a --limit up to ${maxLimit}`;
  return (
    <ResultShell
      jobId={data.job_id as string | undefined}
      label={noun}
      data={data}
    >
      {total > 1 && (
        <ListSearchBar
          search={search}
          setSearch={setSearch}
          hasItems={total > 0}
        />
      )}
      {hosts.map((host) => {
        const visible = host.rows.filter((r) =>
          matches(search, ...rowText(shown, r)),
        );
        if (search && visible.length === 0 && !host.error) return null;
        // A skipped, not_found, timed-out or pending host carries an error,
        // but it did not fail. A pending host waits for the confirm of the
        // controller.
        const status: RowStatus =
          host.status === RowStatus.skipped ||
          host.status === RowStatus.not_found ||
          host.status === RowStatus.timeout ||
          host.status === RowStatus.pending
            ? host.status
            : host.status === RowStatus.failed || host.error
              ? RowStatus.failed
              : RowStatus.ok;
        return (
          <div
            key={host.hostname}
            data-host={host.hostname}
            className="border-b border-border/50 last:border-0"
          >
            <HostGroupHeader
              hostname={host.hostname}
              status={status}
              detail={
                status !== RowStatus.ok
                  ? status.replace("_", " ")
                  : def.http_method !== "GET"
                    ? host.changed
                      ? "changed"
                      : "unchanged"
                    : countOf(def, host.rows)
              }
            />
            {host.error &&
              status !== RowStatus.skipped &&
              status !== RowStatus.not_found &&
              status !== RowStatus.pending && (
                <HostError>{host.error}</HostError>
              )}
            {/* A skipped or not_found host says why, as the CLI does under
                Details. */}
            {host.error &&
              (status === RowStatus.skipped ||
                status === RowStatus.not_found ||
                status === RowStatus.pending) && (
                <Text variant="muted" as="p" className="px-4 pb-2">
                  {host.error}
                </Text>
              )}
            {visible.map((r) => (
              <div
                key={JSON.stringify(r)}
                className="flex flex-wrap items-center gap-x-4 gap-y-1 border-b border-border/30 px-4 py-2 pl-9 last:border-0"
              >
                <Pairs cols={shown} item={r} strongFirst />
                {/* A list in the row, such as the disks of a host: one
                      line for each item, under the row. */}
                {shown
                  .filter((c) => c.kind === "list" && Array.isArray(r[c.name]))
                  .flatMap((c) =>
                    (r[c.name] as Record<string, unknown>[]).map((item, k) => (
                      <div
                        key={`${c.name}-${k}`}
                        className="flex w-full flex-wrap items-center gap-x-4 gap-y-1 pl-4"
                      >
                        <Pairs cols={c.columns ?? []} item={item} strongFirst />
                      </div>
                    )),
                  )}
              </div>
            ))}
            {host.truncated && (
              <p data-truncated className="px-4 py-2 pl-9 text-body">
                <Text variant="warn" as="span">
                  truncated
                </Text>{" "}
                <Text variant="muted" as="span">
                  {more}
                </Text>
              </p>
            )}
          </div>
        );
      })}
    </ResultShell>
  );
}
