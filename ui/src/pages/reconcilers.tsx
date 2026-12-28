import { useSearchParams } from "react-router-dom";
import { unwrap, usePolling } from "@/hooks/use-polling";
import { useAuth } from "@/hooks/use-auth";
import { ListPage } from "@/components/layout/list-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { Time } from "@/components/ui/time";
import { SourceTag } from "@/components/domain/source-tag";
import { processLabel } from "@/lib/reconciler";
import { ReconcilerState, type ReconcilerList } from "@/sdk/gen/schemas";
import { getReconcilers } from "@/sdk/gen/reconciler-api-reconciler/reconciler-api-reconciler";

/**
 * Reconcilers lists the background loops of osapi, of the controller, of the
 * agents and of NATS, in groups by the process that runs them. A row opens
 * the page of the reconciler, which has its actions: the list has none.
 */
export function Reconcilers() {
  const { canCall } = useAuth();
  const [params] = useSearchParams();

  const list = usePolling(
    async () =>
      unwrap<ReconcilerList>(
        await getReconcilers(),
        "Failed to fetch the reconcilers",
      ),
    [],
    { enabled: canCall("GetReconcilers") },
  );

  if (!canCall("GetReconcilers")) {
    return <PermissionDenied title="Reconcilers" what="the reconcilers" />;
  }

  const all = list.data?.items ?? [];
  const status = params.get("status");
  // The rows of one process are together, so each group has one heading.
  const rows = all
    .filter((r) => !status || r.status === status)
    .sort((a, b) => a.process.localeCompare(b.process));
  const inGroup = (p: string) => rows.filter((r) => r.process === p).length;

  return (
    <ListPage
      title="Reconcilers"
      description="The background loops of the controller, the agents and NATS."
      filter={{
        // The API leaves out a count of 0.
        options: Object.values(ReconcilerState).map((s) => ({
          value: s,
          count: list.data?.status_counts?.[s] ?? 0,
        })),
        total: list.data?.total_items ?? 0,
      }}
      loading={list.loading}
      error={list.error}
      onRetry={list.refresh}
      rows={rows}
      getRowKey={(r) => r.name}
      status={(r) => r.status ?? "unknown"}
      statusTitle={(r) => r.last_error}
      name={(r) => (
        <>
          {r.name}{" "}
          <span className="text-small font-normal text-text-muted">
            {r.kind}
          </span>{" "}
          <SourceTag source={r.source} />
        </>
      )}
      to={(r) => `/reconcilers/${encodeURIComponent(r.name)}`}
      group={(r) => `${processLabel(r.process)} · ${inGroup(r.process)}`}
      empty="No process runs a reconciler."
      columns={[
        { header: "Runs on", cell: (r) => r.runs_on },
        // The API leaves out a ready of 0.
        { header: "Ready", cell: (r) => `${r.ready ?? 0}/${r.keys}` },
        {
          header: "Last sync",
          cell: (r) => (r.last_run ? <Time value={r.last_run} /> : "never"),
        },
      ]}
    />
  );
}
