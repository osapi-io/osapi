import { useState } from "react";
import { unwrap } from "@/hooks/use-polling";
import { useStatus } from "@/hooks/use-status";
import { DataTable } from "@/components/ui/data-table";
import { SectionLabel } from "@/components/ui/section-label";
import { Text } from "@/components/ui/text";
import { Host } from "@/components/domain/host";
import type {
  ClusterMigrationHost,
  ClusterMigrationPlan,
  InstallMigration,
} from "@/sdk/gen/schemas";
import { getClusterMigration } from "@/sdk/gen/cluster-api-cluster/cluster-api-cluster";

/** The plan of one migration: its name, and its answer or the error of its read. */
interface Plan {
  name: string;
  answer?: ClusterMigrationPlan;
  error?: string;
}

/**
 * States is each migration of a host, with its number, its state, why it
 * did not run and what it changes, as the API gives them. With onPlan, each
 * migration has a button that shows its plan.
 */
function States({
  ms,
  onPlan,
}: {
  ms: InstallMigration[];
  onPlan?: (name: string) => void;
}) {
  const statusColor = useStatus();
  if (!ms.length) {
    return <>none</>;
  }

  return (
    <div className="space-y-1">
      {ms.map((m) => (
        <div key={`${m.module} ${m.number}`}>
          {String(m.number).padStart(4, "0")} {m.name}:{" "}
          <Text variant={statusColor.text(m.state)}>{m.state}</Text>
          {m.why && <Text variant="muted"> · {m.why}</Text>}
          {onPlan && (
            <button
              type="button"
              className="ml-2 text-primary hover:underline"
              onClick={() => onPlan(m.name)}
            >
              plan ›
            </button>
          )}
          {m.changes?.map((c) => (
            <Text key={c} variant="mono" as="p">
              {c}
            </Text>
          ))}
        </div>
      ))}
    </div>
  );
}

/** Hosts is a table of hosts and their migrations, as the API gives them. */
function Hosts({
  hosts,
  empty,
  onPlan,
}: {
  hosts: ClusterMigrationHost[];
  empty: string;
  onPlan?: (name: string) => void;
}) {
  return (
    <DataTable
      rows={hosts}
      getRowKey={(h) => h.machine_id}
      empty={empty}
      columns={[
        {
          header: "Host",
          cell: (h) => (
            <Host
              id={h.machine_id}
              name={h.host}
              to={h.agent ? `/agents/${h.host}` : undefined}
            />
          ),
        },
        { header: "Agent", cell: (h) => (h.agent ? "yes" : "no") },
        {
          header: "Migrations",
          cell: (h) => <States ms={h.migrations} onPlan={onPlan} />,
        },
        {
          header: "Note",
          cell: (h) =>
            h.note ? <Text variant="muted">{h.note}</Text> : "none",
        },
      ]}
    />
  );
}

/**
 * ClusterMigrations is the state of each migration of the build of the
 * controller on each host, as osapi client cluster migration list prints
 * it. With canPlan, the plan button of a migration shows, under the table,
 * what it changes on each host where it is pending, as osapi client cluster
 * migration get prints it. The page reads a plan only when a person asks
 * for it, because the read sends a job to each such host.
 */
export function ClusterMigrations({
  hosts,
  canPlan,
}: {
  hosts: ClusterMigrationHost[];
  canPlan: boolean;
}) {
  const [plan, setPlan] = useState<Plan | null>(null);
  const show = async (name: string) => {
    if (plan?.name === name) {
      setPlan(null);
      return;
    }
    setPlan({ name });
    const fallback = "Failed to fetch the plan of the migration";
    let next: Plan;
    try {
      next = {
        name,
        answer: unwrap<ClusterMigrationPlan>(
          await getClusterMigration(name),
          fallback,
        ),
      };
    } catch (e) {
      next = { name, error: e instanceof Error ? e.message : fallback };
    }
    // A later click replaces the plan that this read is for.
    setPlan((p) => (p?.name === name ? next : p));
  };

  return (
    <div className="space-y-6">
      <Hosts
        hosts={hosts}
        empty="A host appears here when the Cluster spec names it or its agent connects."
        onPlan={canPlan ? (name) => void show(name) : undefined}
      />
      {plan && (
        <div className="space-y-2">
          <SectionLabel>Plan of {plan.name}</SectionLabel>
          {!plan.answer && !plan.error && (
            <Text variant="muted" as="p">
              Reading the plan
            </Text>
          )}
          {plan.error && (
            <Text variant="error" as="p">
              {plan.error}
            </Text>
          )}
          {plan.answer && (
            <Hosts
              hosts={plan.answer.hosts}
              empty="The migration ran on each host."
            />
          )}
        </div>
      )}
    </div>
  );
}
