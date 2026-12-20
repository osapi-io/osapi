import { RefreshCw } from "lucide-react";
import { DataTable } from "@/components/ui/data-table";
import { IconButton } from "@/components/ui/icon-button";
import { SectionLabel } from "@/components/ui/section-label";
import { Text } from "@/components/ui/text";
import { useStatus } from "@/hooks/use-status";
import { formatAgeSince } from "@/lib/format";
import type {
  ReconcilerDetail as Detail,
  ReconcilerHost,
  ReconcilerKeyResult,
} from "@/sdk/gen/schemas";

interface ReconcilerDetailProps {
  detail: Detail;
  /** Puts one key in the queue. Each result has a Run only with it. */
  onRun?: (key: string) => void;
  /** The keys whose run the API took, until the next read. */
  queued?: ReadonlySet<string>;
  busy?: boolean;
}

/**
 * ReconcilerDetail is what osapi client reconciler get prints under the
 * status: the hosts of a reconciler in mode each, and the result of each key.
 * It shows the hosts only when the answer has them, so it compares no mode.
 */
export function ReconcilerDetail({
  detail,
  onRun,
  queued,
  busy = false,
}: ReconcilerDetailProps) {
  const statusColor = useStatus();
  const hosts = detail.hosts ?? [];

  return (
    <div className="space-y-4">
      {hosts.length > 0 && (
        <div>
          <SectionLabel>Hosts ({hosts.length})</SectionLabel>
          <DataTable
            rows={hosts}
            getRowKey={(h: ReconcilerHost) => h.host}
            columns={[
              { header: "Host", cell: (h) => h.host },
              { header: "Queue", cell: (h) => h.queue },
              { header: "Keys", cell: (h) => h.keys },
              {
                header: "Last run",
                cell: (h) => formatAgeSince(h.last_run) || "never",
              },
              {
                header: "Last error",
                cell: (h) => <LastError error={h.last_error} />,
              },
            ]}
          />
        </div>
      )}
      <div>
        <SectionLabel>Results ({detail.results.length})</SectionLabel>
        <DataTable
          rows={detail.results}
          getRowKey={(r: ReconcilerKeyResult) => `${r.key} ${r.host ?? ""}`}
          empty="No key was reconciled yet."
          columns={[
            {
              header: "Key",
              cell: (r) => <Text variant="mono">{r.key}</Text>,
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
            { header: "Time", cell: (r) => formatAgeSince(r.time) },
            ...(onRun
              ? [
                  {
                    header: "",
                    align: "right" as const,
                    cell: (r: ReconcilerKeyResult) =>
                      queued?.has(r.key) ? (
                        <Text variant="muted">queued</Text>
                      ) : (
                        <IconButton
                          icon={RefreshCw}
                          title={`Run ${r.key} now`}
                          disabled={busy}
                          onClick={(e) => {
                            e.stopPropagation();
                            onRun(r.key);
                          }}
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
