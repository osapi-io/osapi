import { useState } from "react";
import { unwrap, usePolling } from "@/hooks/use-polling";
import { useAuth } from "@/hooks/use-auth";
import { useStatus } from "@/hooks/use-status";
import { DetailPage } from "@/components/layout/detail-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { ActionButtons, type Action } from "@/components/ui/action-buttons";
import { DataTable } from "@/components/ui/data-table";
import { ErrorBanner } from "@/components/ui/error-banner";
import { SectionLabel } from "@/components/ui/section-label";
import { Text } from "@/components/ui/text";
import { Time } from "@/components/ui/time";
import { Host } from "@/components/domain/host";
import { RolloutGateCard } from "@/components/domain/rollout-gate-card";
import { ClusterMigrations } from "@/components/domain/cluster-migrations";
import type {
  ClusterBatchStatus,
  ClusterHostMigration,
  ClusterHostStatus,
  ClusterMigrationList,
  ClusterRolloutStatus,
} from "@/sdk/gen/schemas";
import {
  getClusterRollout,
  listClusterMigrations,
  resumeClusterRollout,
} from "@/sdk/gen/cluster-api-cluster/cluster-api-cluster";

/**
 * Migrations is each migration of the upgrade of a host, with its state and
 * why it did not run, as the API gives them.
 */
function Migrations({ ms }: { ms?: ClusterHostMigration[] }) {
  const statusColor = useStatus();
  if (!ms?.length) {
    return <>none</>;
  }

  return (
    <div className="space-y-1">
      {ms.map((m) => (
        <div key={`${m.module} ${m.number}`}>
          {String(m.number).padStart(4, "0")} {m.name}:{" "}
          <Text variant={statusColor.text(m.state)}>{m.state}</Text>
          {m.why && <Text variant="muted"> · {m.why}</Text>}
        </div>
      ))}
    </div>
  );
}

/**
 * Batch is one batch of the rollout: its state, its times, its gates and its
 * hosts, each with its upgrade: its versions, its step, the jobs that its
 * drain waits for, its start and its migrations.
 */
function Batch({ batch }: { batch: ClusterBatchStatus }) {
  const statusColor = useStatus();

  return (
    <div className="space-y-2">
      <SectionLabel>
        Batch {batch.number} ·{" "}
        <Text variant={statusColor.text(batch.state)}>{batch.state}</Text>
        {batch.started && (
          <>
            {" "}
            · started <Time value={batch.started} />
          </>
        )}
        {batch.ended && (
          <>
            {" "}
            · ended <Time value={batch.ended} />
          </>
        )}
      </SectionLabel>
      {(batch.gates ?? []).map((g) => (
        <Text key={g.id} variant="muted" as="p">
          Gate {g.id}, {g.kind}:{" "}
          <Text variant={statusColor.text(g.state)}>{g.state}</Text>
          {g.by && ` by ${g.by}`}
          {g.at && (
            <>
              {" "}
              <Time value={g.at} />
            </>
          )}
          {g.reason && ` · ${g.reason}`}
        </Text>
      ))}
      <DataTable
        rows={batch.hosts}
        getRowKey={(h: ClusterHostStatus) => h.machine_id}
        columns={[
          {
            header: "Status",
            cell: (h) => (
              <Text variant={statusColor.text(h.state)}>{h.state}</Text>
            ),
          },
          {
            header: "Host",
            cell: (h) => (
              <Host
                id={h.machine_id}
                name={h.hostname || h.address}
                to={h.hostname ? `/agents/${h.hostname}` : undefined}
              />
            ),
          },
          {
            header: "Upgrade",
            cell: (h) => (h.to ? `${h.from || "unknown"} to ${h.to}` : "-"),
          },
          {
            header: "Step",
            cell: (h) =>
              h.step
                ? `${h.step}${h.jobs != null ? ` · ${h.jobs} jobs` : ""}`
                : "-",
          },
          {
            header: "Started",
            cell: (h) => (h.started ? <Time value={h.started} /> : "-"),
          },
          { header: "Error", cell: (h) => h.error || "none" },
          {
            header: "Ended",
            cell: (h) => (h.at ? <Time value={h.at} /> : "-"),
          },
          {
            header: "Migrations",
            cell: (h) => <Migrations ms={h.migrations} />,
          },
        ]}
      />
    </div>
  );
}

/**
 * RolloutPage is the rollout of the Cluster spec at /rollout, as osapi client
 * cluster rollout get prints it: the state, the failures against the budget,
 * each batch with its gates and its hosts, and the gate that waits, with
 * Approve and Deny for a role that may decide. Resume, which asks first,
 * retries the failed and the held hosts, and puts a denied gate back. The
 * Migrations tab is the state of each migration on each host, as osapi
 * client cluster migration list prints it.
 */
export function RolloutPage() {
  const { canCall } = useAuth();
  const [actionError, setActionError] = useState<string | null>(null);
  const rollout = usePolling(
    async () =>
      unwrap<ClusterRolloutStatus>(
        await getClusterRollout(),
        "Failed to fetch the rollout",
      ),
    [],
    { enabled: canCall("GetClusterRollout") },
  );
  const migrations = usePolling(
    async () =>
      unwrap<ClusterMigrationList>(
        await listClusterMigrations(),
        "Failed to fetch the migrations",
      ),
    [],
    { enabled: canCall("ListClusterMigrations") },
  );

  if (!canCall("GetClusterRollout")) {
    return <PermissionDenied title="Rollout" what="the Cluster spec" />;
  }

  const r = rollout.data;
  const pending = r?.batches.find((b) =>
    (b.gates ?? []).some((g) => g.id === r.gate),
  );
  const gate = pending?.gates?.find((g) => g.id === r?.gate);
  const counts = Object.entries(r?.state_counts ?? {});
  const resume = async () => {
    setActionError(null);
    try {
      const res = await resumeClusterRollout(r?.revision ?? 0);
      if (res.status !== 204) {
        setActionError(
          (res.data as { error?: string } | undefined)?.error ??
            "Failed to resume the rollout",
        );
        return;
      }
      await rollout.refresh();
    } catch (e) {
      setActionError(
        e instanceof Error ? e.message : "Failed to resume the rollout",
      );
    }
  };
  const actions: Action[] =
    r?.resumable && canCall("ResumeClusterRollout")
      ? [
          {
            label: "Resume",
            primary: true,
            onSelect: resume,
            confirm: {
              title: `Resume revision ${r.revision}`,
              message:
                "Retry each failed and each held host, and put a denied gate back to pending?",
              confirmLabel: "Resume",
            },
          },
        ]
      : [];

  return (
    <DetailPage
      parent={{ label: "The cluster reconciler", to: "/reconcilers/cluster" }}
      title="Rollout"
      status={r?.state}
      subtitle={
        r &&
        r.state !== "none" && (
          <p className="mt-1 flex flex-wrap gap-x-4">
            <span>Revision {r.revision}</span>
            <Text variant={r.failures > r.max_failures ? "error" : "muted"}>
              Failures {r.failures} of {r.max_failures}
            </Text>
            {counts.map(([state, n]) => (
              <span key={state}>
                {state} {n}
              </span>
            ))}
          </p>
        )
      }
      actions={actions.length > 0 && <ActionButtons actions={actions} />}
      loading={rollout.loading}
      error={rollout.error}
      actionError={actionError}
      onRetry={rollout.refresh}
      raw={r}
      tabs={
        r
          ? [
              {
                id: "batches",
                label: "Batches",
                count: r.batches.length,
                content: (
                  <div className="space-y-6">
                    {gate && pending && (
                      <RolloutGateCard
                        gate={gate}
                        batch={pending.number}
                        canApprove={canCall("ApproveClusterGate")}
                        canDeny={canCall("DenyClusterGate")}
                        onRefresh={rollout.refresh}
                      />
                    )}
                    {r.batches.length === 0 ? (
                      <Text variant="muted" as="p">
                        The Cluster spec has no rollout.
                      </Text>
                    ) : (
                      r.batches.map((b) => <Batch key={b.number} batch={b} />)
                    )}
                  </div>
                ),
              },
              ...(canCall("ListClusterMigrations")
                ? [
                    {
                      id: "migrations",
                      label: "Migrations",
                      count: migrations.data?.total_items,
                      content: (
                        <>
                          {migrations.error && (
                            <ErrorBanner
                              message={migrations.error}
                              onRetry={() => void migrations.refresh()}
                              className="mb-4"
                            />
                          )}
                          {migrations.data ? (
                            <ClusterMigrations
                              hosts={migrations.data.items}
                              canPlan={canCall("GetClusterMigration")}
                            />
                          ) : (
                            !migrations.error && (
                              <Text variant="muted" as="p">
                                Reading the migrations
                              </Text>
                            )
                          )}
                        </>
                      ),
                    },
                  ]
                : []),
            ]
          : []
      }
    />
  );
}
