import { useState, useEffect } from "react";
import { useSearchParams } from "react-router-dom";
import { Download, Loader2 } from "lucide-react";
import { Host } from "@/components/domain/host";
import { ListPage } from "@/components/layout/list-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { DataTable } from "@/components/ui/data-table";
import { ErrorBanner } from "@/components/ui/error-banner";
import { SearchBox } from "@/components/ui/search-box";
import { SectionLabel } from "@/components/ui/section-label";
import { TextLink } from "@/components/ui/text-link";
import { Time } from "@/components/ui/time";
import { useAuth } from "@/hooks/use-auth";
import { unwrap, usePolling } from "@/hooks/use-polling";
import { useVimScroll } from "@/hooks/use-vim-scroll";
import { patchParams } from "@/lib/search-params";
import {
  getAuditExport,
  getAuditLogs,
  getAuditSinks,
} from "@/sdk/gen/audit-log-api-audit/audit-log-api-audit";
import type {
  AuditEntry,
  AuditSink,
  ExportAuditResponse,
  ListAuditResponse,
  SinksResponse,
} from "@/sdk/gen/schemas";

const PAGE_SIZE = 20;

// The filters of the list, as osapi client audit list has them. The
// controller filters the whole log, so a page of the list is a page of the
// entries that match.
interface Filters {
  reads: boolean;
  user: string;
  operation: string;
  status: string;
}

/**
 * Audit is the audit log, the newest first: a status for the result, the
 * operation in plain words, and who made it. The changes show at first; a
 * chip adds the reads. A row opens its entry at /audit/<id>. Under the
 * table, the sinks that the controller pushes the log to, with the fields
 * of osapi client audit sink list.
 */
export function Audit() {
  useVimScroll();
  const { canCall } = useAuth();

  const [exportError, setError] = useState<string | null>(null);
  const [exporting, setExporting] = useState(false);
  // The filters and the page are in the URL, so Back, a reload and a shared
  // link keep them. Reads are hidden at first: the UI's own polling reads
  // fill the log, and what an operator looks for is a change.
  const [params, setParams] = useSearchParams();
  const applied: Filters = {
    reads: params.get("reads") === "true",
    user: params.get("user") ?? "",
    operation: params.get("operation") ?? "",
    status: params.get("status") ?? "",
  };
  const offset = Number(params.get("offset")) || 0;
  const setFilter = (
    patch: Parameters<typeof patchParams>[1],
    replace = false,
  ) => setParams((p) => patchParams(p, patch), { replace });

  // The text fields apply when the typing stops, not at each key. A link
  // that changes the URL, such as Back, sets the fields again.
  const [filters, setFilters] = useState<Filters>(applied);
  const [seen, setSeen] = useState(params.toString());
  if (seen !== params.toString()) {
    setSeen(params.toString());
    setFilters(applied);
  }
  const typed =
    filters.user !== applied.user ||
    filters.operation !== applied.operation ||
    filters.status !== applied.status;
  useEffect(() => {
    if (!typed) return;
    const t = setTimeout(
      () =>
        setFilter(
          {
            user: filters.user,
            operation: filters.operation,
            status: filters.status,
            offset: 0,
          },
          true,
        ),
      300,
    );
    return () => clearTimeout(t);
    // setFilter is new on each render; the filters decide the write.
    // oxlint-disable-next-line react-hooks/exhaustive-deps
  }, [typed, filters.user, filters.operation, filters.status]);

  // One call for each poll: each call writes a read entry to the log. The
  // answer counts the writes and the reads whatever the chip, for the two.
  const logs = usePolling(
    async () => {
      const status = Number(applied.status);
      return unwrap<ListAuditResponse>(
        await getAuditLogs({
          limit: PAGE_SIZE,
          offset,
          writes: applied.reads ? undefined : true,
          user: applied.user.trim() || undefined,
          operation: applied.operation.trim() || undefined,
          status: Number.isInteger(status) && status > 0 ? status : undefined,
        }),
        "Failed to fetch audit logs",
      );
    },
    [offset, applied.reads, applied.user, applied.operation, applied.status],
    { enabled: canCall("GetAuditLogs") },
  );
  const error = exportError ?? logs.error;

  const handleExport = async () => {
    setExporting(true);
    try {
      // The export answers a page at a time: read each page, to the last.
      const items: AuditEntry[] = [];
      let after: string | undefined;
      let failed = false;
      do {
        const result = await getAuditExport(after ? { after } : undefined);
        if (result.status !== 200) {
          failed = true;
          break;
        }
        const page = result.data as ExportAuditResponse;
        items.push(...(page.items ?? []));
        after = page.next || undefined;
      } while (after);
      if (!failed) {
        setError(null);
        const exportData = { total_items: items.length, items };
        const blob = new Blob([JSON.stringify(exportData, null, 2)], {
          type: "application/json",
        });
        const url = URL.createObjectURL(blob);
        const a = document.createElement("a");
        a.href = url;
        a.download = `audit-export-${new Date().toISOString().slice(0, 10)}.json`;
        a.click();
        URL.revokeObjectURL(url);
      } else {
        setError("Failed to export audit logs");
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : "Failed to export audit logs");
    } finally {
      setExporting(false);
    }
  };

  if (!canCall("GetAuditLogs")) {
    return <PermissionDenied title="Audit Log" what="audit entries" />;
  }

  const total = logs.data?.total_items ?? 0;

  return (
    <ListPage<AuditEntry>
      title="Audit Log"
      description="Who changed what, through the API or on a host, the newest first."
      actions={
        <>
          <SearchBox
            value={filters.user}
            onChange={(user) => setFilters({ ...filters, user })}
            onClose={() => setFilters({ ...filters, user: "" })}
            placeholder="User"
            autoFocus={false}
            inputClassName="w-36"
          />
          <SearchBox
            value={filters.operation}
            onChange={(operation) => setFilters({ ...filters, operation })}
            onClose={() => setFilters({ ...filters, operation: "" })}
            placeholder="Operation or path"
            autoFocus={false}
            inputClassName="w-36"
          />
          <SearchBox
            value={filters.status}
            onChange={(status) => setFilters({ ...filters, status })}
            onClose={() => setFilters({ ...filters, status: "" })}
            placeholder="HTTP status"
            autoFocus={false}
            inputClassName="w-24"
          />
          <Button
            variant="secondary"
            size="sm"
            onClick={handleExport}
            disabled={exporting}
          >
            {exporting ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
            ) : (
              <Download className="h-3.5 w-3.5" />
            )}
            Export JSON
          </Button>
        </>
      }
      // The first chip is the changes: the UI's own polling reads fill the
      // log, and what an operator looks for is a change.
      filter={{
        param: "reads",
        options: [
          {
            value: "true",
            label: "With reads",
            // Each entry is a write or a read.
            count: logs.data ? logs.data.writes + logs.data.reads : undefined,
          },
        ],
        total: logs.data?.writes,
        allLabel: "Changes",
      }}
      loading={logs.loading}
      error={error}
      onRetry={logs.error ? logs.refresh : undefined}
      rows={logs.data?.items ?? []}
      getRowKey={(e) => e.id}
      status={(e) => e.result}
      statusTitle={(e) => `HTTP ${e.response_code}`}
      nameHeader="Operation"
      name={(e) => (
        <>
          {e.what}{" "}
          <span className="text-small font-normal text-text-muted">
            {e.path || e.target}
          </span>
        </>
      )}
      to={(e) => `/audit/${encodeURIComponent(e.id)}`}
      empty={
        applied.reads
          ? "No entry matches the filters."
          : "No change matches the filters. Each change through the API or on a host writes an entry."
      }
      columns={[
        {
          header: "User",
          cell: (e) => (
            <span className="inline-flex items-center gap-2">
              <Badge variant="muted">{e.actor}</Badge>
              {e.actor === "agent" ? (
                <Host id={e.user} name={e.hostname} />
              ) : (
                <span className="font-mono text-code">{e.user}</span>
              )}
            </span>
          ),
        },
        {
          header: "Time",
          cell: (e) => (
            <span className="whitespace-nowrap">
              <Time value={e.timestamp} absolute />
            </span>
          ),
        },
        {
          header: "Links",
          cell: (e) => <EntryLinks entry={e} />,
        },
      ]}
      page={{ limit: PAGE_SIZE, total }}
    >
      {canCall("GetAuditSinks") && <Sinks />}
    </ListPage>
  );
}

/**
 * Sinks is each sink of controller.audit.sinks, as osapi client audit sink
 * list shows it: where it sends, its reconciler, which opens the page of its
 * loop, the seq of the last entry that it took, the entries that it did not
 * take yet, and its last delivery and error.
 */
function Sinks() {
  const sinks = usePolling(
    async () =>
      unwrap<SinksResponse>(
        await getAuditSinks(),
        "Failed to fetch the sinks of the audit log",
      ),
    [],
  );
  return (
    <section className="mt-6">
      <SectionLabel>Sinks</SectionLabel>
      {sinks.error && <ErrorBanner message={sinks.error} className="mb-4" />}
      <DataTable<AuditSink>
        rows={sinks.data?.items ?? []}
        getRowKey={(s) => s.name}
        empty="The controller pushes the log to no sink. Add one to controller.audit.sinks."
        columns={[
          {
            header: "Name",
            cell: (s) => <span className="font-semibold">{s.name}</span>,
          },
          {
            header: "Type",
            cell: (s) => <Badge variant="muted">{s.type}</Badge>,
          },
          {
            header: "Destination",
            cell: (s) => (
              <span className="font-mono text-code">{s.destination}</span>
            ),
          },
          {
            header: "Reconciler",
            cell: (s) => (
              <TextLink to={`/reconcilers/${encodeURIComponent(s.reconciler)}`}>
                {s.reconciler}
              </TextLink>
            ),
          },
          { header: "Position", cell: (s) => s.position },
          { header: "Backlog", cell: (s) => s.backlog },
          {
            header: "Delivered",
            cell: (s) =>
              s.delivered_at ? <Time value={s.delivered_at} absolute /> : "-",
          },
          {
            header: "Last error",
            cell: (s) =>
              s.error ? (
                <span>
                  {s.error}
                  {s.error_at && (
                    <span className="text-small text-text-muted">
                      {" "}
                      <Time value={s.error_at} absolute />
                    </span>
                  )}
                </span>
              ) : (
                "-"
              ),
          },
        ]}
      />
    </section>
  );
}

/**
 * The links of an entry to its job, its trace and the agent of the machine
 * that the API names in its hostname.
 */
function EntryLinks({ entry: e }: { entry: AuditEntry }) {
  const host = e.hostname;
  const links: [string, string][] = [
    ...(e.job_id ? [["job", `/jobs/${e.job_id}`] as [string, string]] : []),
    ...(e.trace_id
      ? [["trace", `/traces/${e.trace_id}`] as [string, string]]
      : []),
    ...(host
      ? [["agent", `/agents/${encodeURIComponent(host)}`] as [string, string]]
      : []),
  ];
  return (
    <span className="flex gap-3">
      {links.map(([label, to]) => (
        // The link opens its page, not the entry of the row.
        <span key={label} onClick={(ev) => ev.stopPropagation()}>
          <TextLink to={to}>{label}</TextLink>
        </span>
      ))}
    </span>
  );
}
