import { useState } from "react";
import { Pause, Play, RefreshCw, Repeat } from "lucide-react";
import { unwrap, usePolling } from "@/hooks/use-polling";
import { useAuth } from "@/hooks/use-auth";
import { formatAgeSince } from "@/lib/format";
import { ContentArea } from "@/components/layout/content-area";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { PageHeader } from "@/components/ui/page-header";
import { DataTable } from "@/components/ui/data-table";
import { EmptyState } from "@/components/ui/empty-state";
import { ErrorBanner } from "@/components/ui/error-banner";
import { IconButton } from "@/components/ui/icon-button";
import { SectionLabel } from "@/components/ui/section-label";
import { Spinner } from "@/components/ui/spinner";
import { Text } from "@/components/ui/text";
import {
  LastError,
  ReconcilerDetail,
} from "@/components/domain/reconciler-detail";
import type {
  ReconcilerDetail as Detail,
  ReconcilerList,
  ReconcilerStatus,
} from "@/sdk/gen/schemas";
import {
  getReconciler,
  getReconcilers,
  pauseReconciler,
  resumeReconciler,
  runReconciler,
} from "@/sdk/gen/reconciler-api-reconciler/reconciler-api-reconciler";

/** A run that the API took, shown as queued until the read after it. */
interface Queued {
  ids: ReadonlySet<string>;
  /** The answer that was on the page at the run: a new one ends it. */
  read: unknown;
}

/** Whether the controller runs it: only such a loop has a Run. */
const controlled = (r: ReconcilerStatus) => r.process === "controller";

/**
 * Reconcilers lists the background loops of osapi, of the controller, of the
 * agents and of NATS, with the columns of osapi client reconciler list, and
 * shows the detail of one under its row. Pause, Resume and Run show only to a
 * role that may call them, and only on a loop that has them: an agent and NATS
 * run theirs with no control, and some loops do not pause.
 */
export function Reconcilers() {
  const { canCall } = useAuth();
  const [open, setOpen] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);
  const [runs, setRuns] = useState<Queued | null>(null);
  const [keyRuns, setKeyRuns] = useState<Queued | null>(null);

  const list = usePolling(
    async () =>
      unwrap<ReconcilerList>(
        await getReconcilers(),
        "Failed to fetch the reconcilers",
      ).items,
    [],
    { enabled: canCall("GetReconcilers") },
  );
  const detail = usePolling(
    async () =>
      open === null
        ? null
        : unwrap<Detail>(
            await getReconciler(open),
            "Failed to fetch the reconciler",
          ),
    [open],
    { enabled: open !== null && canCall("GetReconciler") },
  );

  if (!canCall("GetReconcilers")) {
    return <PermissionDenied title="Reconcilers" what="the reconcilers" />;
  }

  const rows: ReconcilerStatus[] = list.data ?? [];
  const queued = (q: Queued | null, read: unknown) =>
    q && q.read === read ? q.ids : new Set<string>();
  const queuedRows = queued(runs, list.data);
  const queuedKeys = queued(keyRuns, detail.data);

  // act sends one action, shows its refusal, and reads the page again.
  const act = async (
    send: () => Promise<{ status: number; data: unknown }>,
    fallback: string,
  ) => {
    setBusy(true);
    setActionError(null);
    try {
      const res = await send();
      if (res.status !== 204) {
        setActionError(
          (res.data as { error?: string } | undefined)?.error ?? fallback,
        );
        return false;
      }
      return true;
    } catch (e) {
      setActionError(e instanceof Error ? e.message : fallback);
      return false;
    } finally {
      setBusy(false);
    }
  };

  const setPaused = async (name: string, paused: boolean) => {
    const ok = await act(
      () => (paused ? pauseReconciler(name) : resumeReconciler(name)),
      paused
        ? "Failed to pause the reconciler"
        : "Failed to resume the reconciler",
    );
    if (ok) {
      await list.refresh();
      if (open === name) await detail.refresh();
    }
  };

  const runAll = async (name: string) => {
    if (
      await act(() => runReconciler(name, {}), "Failed to run the reconciler")
    ) {
      setRuns({ ids: new Set([name]), read: list.data });
    }
  };

  const runKey = async (key: string) => {
    if (open === null) return;
    const name = open;
    if (
      await act(
        () => runReconciler(name, { key }),
        "Failed to run the reconciler",
      )
    ) {
      setKeyRuns({ ids: new Set([key]), read: detail.data });
    }
  };

  const canPause = canCall("PauseReconciler");
  const canResume = canCall("ResumeReconciler");
  const canRun = canCall("RunReconciler");
  const hasActions = canPause || canResume || canRun;

  return (
    <ContentArea>
      <PageHeader
        title="Reconcilers"
        subtitle="The background loops of the controller, the agents and NATS"
      />

      {list.loading && <Spinner />}
      {list.error && <ErrorBanner message={list.error} />}
      {actionError && <ErrorBanner message={actionError} />}

      {!list.loading && !list.error && rows.length === 0 && (
        <EmptyState
          icon={<Repeat className="h-8 w-8 text-text-muted" />}
          message="No process runs a reconciler."
        />
      )}

      {rows.length > 0 && (
        <>
          <SectionLabel>Reconcilers ({rows.length})</SectionLabel>
          <DataTable
            rows={rows}
            getRowKey={(r) => r.name}
            onRowClick={(r) => setOpen(open === r.name ? null : r.name)}
            expanded={(r) =>
              open !== r.name ? undefined : detail.error ? (
                <ErrorBanner message={detail.error} />
              ) : detail.data ? (
                <ReconcilerDetail
                  detail={detail.data}
                  onRun={canRun && controlled(r) ? runKey : undefined}
                  queued={queuedKeys}
                  busy={busy}
                />
              ) : (
                <div className="flex items-center justify-center py-4">
                  <Spinner size="inline" />
                </div>
              )
            }
            columns={[
              {
                header: "Name",
                cell: (r) => <Text className="font-semibold">{r.name}</Text>,
              },
              { header: "Kind", cell: (r) => r.kind },
              { header: "Process", cell: (r) => r.process },
              { header: "Mode", cell: (r) => r.mode },
              { header: "Leader", cell: (r) => r.leader || "none" },
              { header: "Paused", cell: (r) => (r.paused ? "yes" : "no") },
              { header: "Queue", cell: (r) => r.queue },
              { header: "Keys", cell: (r) => r.keys },
              {
                header: "Last run",
                cell: (r) => formatAgeSince(r.last_run) || "never",
              },
              {
                header: "Last error",
                cell: (r) => <LastError error={r.last_error} />,
              },
              ...(hasActions
                ? [
                    {
                      header: "",
                      align: "right" as const,
                      cell: (r: ReconcilerStatus) => (
                        <div className="flex items-center justify-end gap-1">
                          {r.paused && canResume && (
                            <IconButton
                              icon={Play}
                              title="Resume"
                              disabled={busy}
                              onClick={(e) => {
                                e.stopPropagation();
                                void setPaused(r.name, false);
                              }}
                            />
                          )}
                          {!r.paused && !r.no_pause && canPause && (
                            <IconButton
                              icon={Pause}
                              title="Pause"
                              disabled={busy}
                              onClick={(e) => {
                                e.stopPropagation();
                                void setPaused(r.name, true);
                              }}
                            />
                          )}
                          {canRun &&
                            controlled(r) &&
                            (queuedRows.has(r.name) ? (
                              <Text variant="muted">queued</Text>
                            ) : (
                              <IconButton
                                icon={RefreshCw}
                                title="Run each key now"
                                disabled={busy}
                                onClick={(e) => {
                                  e.stopPropagation();
                                  void runAll(r.name);
                                }}
                              />
                            ))}
                        </div>
                      ),
                    },
                  ]
                : []),
            ]}
          />
        </>
      )}
    </ContentArea>
  );
}
