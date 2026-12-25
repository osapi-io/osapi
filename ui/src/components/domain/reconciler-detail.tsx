import { DataTable } from "@/components/ui/data-table";
import { ActionMenu } from "@/components/ui/action-menu";
import { Time } from "@/components/ui/time";
import { SectionLabel } from "@/components/ui/section-label";
import { Text } from "@/components/ui/text";
import { useStatus } from "@/hooks/use-status";
import type { Hostnames } from "@/hooks/use-hostnames";
import { Host } from "@/components/domain/host";
import type {
  ReconcilerDetail as Detail,
  ReconcilerHost,
  ReconcilerKeyResult,
} from "@/sdk/gen/schemas";

interface ReconcilerKeysProps {
  detail: Detail;
  /** Puts one key in the queue. Each result has a Run only with it. */
  onRun?: (key: string) => void | Promise<void>;
  /** The keys whose run the API took, until the next read. */
  queued?: ReadonlySet<string>;
  /** The hostname of each machine ID: a key that is one shows the host. */
  names?: Hostnames;
}

/** ReconcilerHosts is the status on each host of a reconciler in mode each. */
export function ReconcilerHosts({ hosts }: { hosts: ReconcilerHost[] }) {
  return (
    <DataTable
      rows={hosts}
      getRowKey={(h: ReconcilerHost) => h.host}
      columns={[
        { header: "Host", cell: (h) => h.host },
        { header: "Queue", cell: (h) => h.queue },
        { header: "Ready", cell: (h) => `${h.ready ?? 0}/${h.keys}` },
        {
          header: "Last run",
          cell: (h) => (h.last_run ? <Time value={h.last_run} /> : "never"),
        },
        {
          header: "Last error",
          cell: (h) => <LastError error={h.last_error} />,
        },
      ]}
    />
  );
}

/**
 * ReconcilerKeys is the result of each key of a reconciler, as osapi client
 * reconciler get prints it, with a Run of each key for a role that may run it.
 */
export function ReconcilerKeys({
  detail,
  onRun,
  queued,
  names = new Map(),
}: ReconcilerKeysProps) {
  const statusColor = useStatus();

  return (
    <div className="space-y-4">
      <div>
        <SectionLabel>Results ({detail.results.length})</SectionLabel>
        <DataTable
          rows={detail.results}
          getRowKey={(r: ReconcilerKeyResult) => `${r.key} ${r.host ?? ""}`}
          empty="No key was reconciled yet."
          columns={[
            {
              header: "Key",
              cell: (r) => <Host id={r.key} names={names} />,
            },
            { header: "Host", cell: (r) => r.host || "-" },
            {
              header: "Outcome",
              cell: (r) => (
                <Text variant={statusColor.text(r.outcome)}>{r.outcome}</Text>
              ),
            },
            { header: "Note", cell: (r) => r.note || "-" },
            { header: "Revision", cell: (r) => r.revision || "-" },
            { header: "Error", cell: (r) => r.error || "none" },
            { header: "Retries", cell: (r) => r.retries },
            { header: "Time", cell: (r) => <Time value={r.time} /> },
            ...(onRun
              ? [
                  {
                    header: "",
                    align: "right" as const,
                    cell: (r: ReconcilerKeyResult) =>
                      queued?.has(r.key) ? (
                        <Text variant="muted">queued</Text>
                      ) : (
                        <ActionMenu
                          label={`Actions for ${r.key}`}
                          items={[
                            {
                              label: "Run now",
                              onSelect: () => onRun(r.key),
                              confirm: {
                                title: `Run ${r.key}`,
                                message: `Put ${r.key} in the queue of ${detail.name}, to reconcile it now?`,
                                confirmLabel: "Run",
                              },
                            },
                          ]}
                        />
                      ),
                  },
                ]
              : []),
          ]}
        />
      </div>
    </div>
  );
}

/** A last error in red on one line; its title holds all of it. */
export function LastError({ error }: { error?: string }) {
  if (!error) return null;
  return (
    <Text variant="error" truncate as="p" className="max-w-xs" title={error}>
      {error}
    </Text>
  );
}
