import { useState, useEffect } from "react";
import { useSearchParams } from "react-router-dom";
import { Download, Loader2 } from "lucide-react";
import { Host } from "@/components/domain/host";
import { ListPage } from "@/components/layout/list-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { SearchBox } from "@/components/ui/search-box";
import { TextLink } from "@/components/ui/text-link";
import { Time } from "@/components/ui/time";
import { useAuth } from "@/hooks/use-auth";
import {
  hostnameOf,
  useHostnames,
  type Hostnames,
} from "@/hooks/use-hostnames";
import { unwrap, usePolling } from "@/hooks/use-polling";
import { useVimScroll } from "@/hooks/use-vim-scroll";
import { actorKind, auditOperation, auditResult } from "@/lib/audit";
import { patchParams } from "@/lib/search-params";
import {
  getAuditExport,
  getAuditLogs,
} from "@/sdk/gen/audit-log-api-audit/audit-log-api-audit";
import type {
  AuditEntry,
  ExportAuditResponse,
  ListAuditResponse,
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
 * chip adds the reads. A row opens its entry at /audit/<id>.
 */
export function Audit() {
  useVimScroll();
  const { canCall } = useAuth();
  const { names } = useHostnames();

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

  // One call for each poll: each call writes a read entry to the log, so
  // the page reads no count of the chip that does not show.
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
  // The list counts only the chip that shows.
  const count = logs.data ? total : undefined;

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
            count: applied.reads ? count : undefined,
          },
        ],
        total: applied.reads ? undefined : count,
        allLabel: "Changes",
      }}
      loading={logs.loading}
      error={error}
      onRetry={logs.error ? logs.refresh : undefined}
      rows={logs.data?.items ?? []}
      getRowKey={(e) => e.id}
      status={(e) => auditResult(e.response_code)}
      statusTitle={(e) => `HTTP ${e.response_code}`}
      nameHeader="Operation"
      name={(e) => (
        <>
          {auditOperation(e)}{" "}
          {e.operation_id && (
            <span className="text-small font-normal text-text-muted">
              {e.path || e.target}
            </span>
          )}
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
              <Badge variant="muted">{actorKind(e)}</Badge>
              {e.actor === "agent" ? (
                <Host id={e.user} names={names} />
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
          cell: (e) => <EntryLinks entry={e} names={names} />,
        },
      ]}
      page={{ limit: PAGE_SIZE, total }}
    />
  );
}

/** The links of an entry to its job, its trace and the agent of its host. */
function EntryLinks({
  entry: e,
  names,
}: {
  entry: AuditEntry;
  names: Hostnames;
}) {
  const host =
    e.actor === "agent"
      ? hostnameOf(names, e.user)
      : e.target
        ? hostnameOf(names, e.target)
        : undefined;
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
