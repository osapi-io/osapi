import { useState } from "react";
import { useParams } from "react-router-dom";
import { unwrap, usePolling } from "@/hooks/use-polling";
import { useAuth } from "@/hooks/use-auth";
import { useTimeline } from "@/hooks/use-timeline";
import { DetailPage } from "@/components/layout/detail-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { ActionButtons, type Action } from "@/components/ui/action-buttons";
import { Text } from "@/components/ui/text";
import { TextLink } from "@/components/ui/text-link";
import { Time } from "@/components/ui/time";
import {
  ReconcilerHosts,
  ReconcilerKeys,
} from "@/components/domain/reconciler-detail";
import { Timeline } from "@/components/domain/timeline";
import type { ReconcilerDetail as Detail } from "@/sdk/gen/schemas";
import {
  getReconciler,
  pauseReconciler,
  resumeReconciler,
  runReconciler,
} from "@/sdk/gen/reconciler-api-reconciler/reconciler-api-reconciler";
import { SourceTag } from "@/components/domain/source-tag";

/** A run that the API took, shown as queued until the read after it. */
interface Queued {
  keys: ReadonlySet<string>;
  /** The answer that was on the page at the run: a new one ends it. */
  read: unknown;
}

/**
 * ReconcilerPage is one reconciler at /reconcilers/<name>: what it does,
 * a summary of its status, and the tabs Timeline, each result of its
 * timeline and each change of it in the audit log, from GET /api/timeline;
 * Hosts in mode each; Keys; and Raw. Run now, and Pause or Resume, are
 * labeled buttons, each only for a role that may call it, and only on a
 * loop that has it: an agent and NATS run theirs with no control, and some
 * loops do not pause. Run now and Pause ask first; Resume undoes a pause,
 * so it does not.
 */
export function ReconcilerPage() {
  const { name = "" } = useParams();
  const { canCall } = useAuth();
  const [actionError, setActionError] = useState<string | null>(null);
  const [runs, setRuns] = useState<Queued | null>(null);

  const detail = usePolling(
    async () =>
      unwrap<Detail>(
        await getReconciler(name),
        "Failed to fetch the reconciler",
      ),
    [name],
    { enabled: canCall("GetReconciler") },
  );
  const timeline = useTimeline({ reconciler: name });

  if (!canCall("GetReconciler")) {
    return <PermissionDenied title={name} what="the reconcilers" />;
  }

  const d = detail.data;
  // A run of all the keys queues the empty key; a run of one queues its key.
  const queued = runs && runs.read === d ? runs.keys : new Set<string>();

  // act sends one action, shows its refusal, and reads the page again.
  const act = async (
    send: () => Promise<{ status: number; data: unknown }>,
    fallback: string,
  ) => {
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
    }
  };
  const setPaused = async (paused: boolean) => {
    const ok = await act(
      () => (paused ? pauseReconciler(name) : resumeReconciler(name)),
      paused
        ? "Failed to pause the reconciler"
        : "Failed to resume the reconciler",
    );
    if (ok) await detail.refresh();
  };
  const run = async (key: string) => {
    const ok = await act(
      () => runReconciler(name, key ? { key } : {}),
      "Failed to run the reconciler",
    );
    if (ok) setRuns({ keys: new Set([key]), read: d });
  };

  const controlled = d?.process === "controller";
  const canRun = canCall("RunReconciler") && controlled;
  const actions: Action[] = d
    ? [
        ...(d.paused && canCall("ResumeReconciler")
          ? [
              {
                label: "Resume",
                primary: true,
                onSelect: () => setPaused(false),
              },
            ]
          : []),
        ...(canRun && !queued.has("")
          ? [
              {
                label: "Run now",
                onSelect: () => run(""),
                confirm: {
                  title: `Run ${name}`,
                  message: `Put each key that ${name} saw in its queue, to reconcile them now?`,
                  confirmLabel: "Run",
                },
              },
            ]
          : []),
        ...(!d.paused && !d.no_pause && canCall("PauseReconciler")
          ? [
              {
                label: "Pause",
                onSelect: () => setPaused(true),
                confirm: {
                  title: `Pause ${name}`,
                  message: `Stop ${name} until a Resume? Its keys stay in its queue, also after a restart of the controller.`,
                  confirmLabel: "Pause",
                },
              },
            ]
          : []),
      ]
    : [];
  const hosts = d?.hosts ?? [];
  const errors =
    d?.results.filter((r) => r.outcome === "error" || r.outcome === "ended")
      .length ?? 0;
  const healthy = hosts.filter((h) => !h.last_error).length;

  return (
    <DetailPage
      parent={{ label: "Reconcilers", to: "/reconcilers" }}
      title={name}
      status={d?.status}
      subtitle={
        d && (
          <>
            {d.description && <p className="text-text">{d.description}</p>}
            <SourceTag source={d.source} />
            <p className="mt-1 flex flex-wrap gap-x-4">
              <span
                title={
                  d.mode === "each"
                    ? `${healthy} of ${hosts.length} hosts have no error`
                    : undefined
                }
              >
                Runs on {d.runs_on}
                {d.mode === "each" && ` ${healthy}/${hosts.length}`}
              </span>
              <span>
                Ready {d.ready ?? 0}/{d.keys}
              </span>
              <span>Queue {d.queue}</span>
              <span>
                Last sync {d.last_run ? <Time value={d.last_run} /> : "never"}
              </span>
              <Text variant={errors > 0 ? "error" : "muted"}>
                Errors {errors}
              </Text>
              {queued.has("") && <span>queued</span>}
              {/* The Cluster reconciler runs the rollout of the spec. */}
              {name === "cluster" && (
                <TextLink to="/rollout">Rollout →</TextLink>
              )}
            </p>
          </>
        )
      }
      actions={actions.length > 0 && <ActionButtons actions={actions} />}
      loading={detail.loading}
      error={detail.error}
      onRetry={detail.refresh}
      actionError={actionError}
      raw={d}
      tabs={
        d
          ? [
              {
                id: "timeline",
                label: "Timeline",
                content: (
                  <Timeline
                    items={timeline.items}
                    error={timeline.error}
                    caption="Each result of the reconciler, and the changes of it and by it in the audit log"
                    empty="No events yet"
                  />
                ),
              },
              ...(d.mode === "each"
                ? [
                    {
                      id: "hosts",
                      label: "Hosts",
                      count: hosts.length,
                      content: (
                        <ReconcilerHosts hosts={hosts} process={d.process} />
                      ),
                    },
                  ]
                : []),
              {
                id: "keys",
                label: "Keys",
                count: d.keys,
                content: (
                  <ReconcilerKeys
                    detail={d}
                    onRun={canRun ? run : undefined}
                    queued={queued}
                  />
                ),
              },
            ]
          : []
      }
    />
  );
}
