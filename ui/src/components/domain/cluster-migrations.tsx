import { useState } from "react";
import { unwrap } from "@/hooks/use-polling";
import { useStatus } from "@/hooks/use-status";
import { DataTable } from "@/components/ui/data-table";
import { Text } from "@/components/ui/text";
import { Host } from "@/components/domain/host";
import type {
  ClusterMigrationHost,
  ClusterMigrationPlan,
  InstallMigration,
} from "@/sdk/gen/schemas";
import { getClusterMigration } from "@/sdk/gen/cluster-api-cluster/cluster-api-cluster";

/** The plan of a migration: loading, its answer, or the error of its read. */
type Plan = "loading" | ClusterMigrationPlan | { error: string };

/** notRan is each migration of host that did not run, as the API gives it. */
function notRan(host: ClusterMigrationHost): InstallMigration[] {
  return host.migrations.filter((m) => m.state !== "ran");
}

/**
 * States is each migration of a host, with its number, its state and why it
 * did not run, as the API gives them.
 */
function States({ ms }: { ms: InstallMigration[] }) {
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
        </div>
      ))}
    </div>
  );
}

/**
 * HostPlan is what each migration of host that did not run changes there,
 * from the row of the host in the plan of the migration.
 */
function HostPlan({
  host,
  plans,
}: {
  host: ClusterMigrationHost;
  plans: Record<string, Plan>;
}) {
  return (
    <div className="space-y-2">
      {notRan(host).map((m) => {
        const p = plans[m.name];
        const row =
          p && p !== "loading" && !("error" in p)
            ? p.hosts.find((h) => h.machine_id === host.machine_id)
            : undefined;
        const changes = row?.migrations.flatMap((x) => x.changes ?? []) ?? [];

        return (
          <div key={m.name}>
            <Text variant="label">
              {String(m.number).padStart(4, "0")} {m.name}
            </Text>
            {(p === undefined || p === "loading") && (
              <Text variant="muted" as="p">
                Reading the plan
              </Text>
            )}
            {p && p !== "loading" && "error" in p && (
              <Text variant="error" as="p">
                {p.error}
              </Text>
            )}
            {row?.note && (
              <Text variant="muted" as="p">
                {row.note}
              </Text>
            )}
            {row &&
              !row.note &&
              (changes.length ? (
                changes.map((c) => (
                  <Text key={c} variant="mono" as="p">
                    {c}
                  </Text>
                ))
              ) : (
                <Text as="p">none</Text>
              ))}
          </div>
        );
      })}
    </div>
  );
}

/**
 * ClusterMigrations is the state of each migration of the build of the
 * controller on each host, as osapi client cluster migration list prints
 * it. With canPlan, a host where a migration did not run expands to what
 * each such migration changes there, as osapi client cluster migration get
 * prints it: the page reads the plan of each migration one time.
 */
export function ClusterMigrations({
  hosts,
  canPlan,
}: {
  hosts: ClusterMigrationHost[];
  canPlan: boolean;
}) {
  const [open, setOpen] = useState<string | null>(null);
  const [plans, setPlans] = useState<Record<string, Plan>>({});
  const read = async (name: string) => {
    setPlans((x) => ({ ...x, [name]: "loading" }));
    try {
      const p = unwrap<ClusterMigrationPlan>(
        await getClusterMigration(name),
        "Failed to fetch the plan of the migration",
      );
      setPlans((x) => ({ ...x, [name]: p }));
    } catch (e) {
      setPlans((x) => ({
        ...x,
        [name]: {
          error:
            e instanceof Error
              ? e.message
              : "Failed to fetch the plan of the migration",
        },
      }));
    }
  };
  const expand = (h: ClusterMigrationHost) => {
    if (open === h.machine_id) {
      setOpen(null);
      return;
    }
    setOpen(h.machine_id);
    for (const m of notRan(h)) {
      if (plans[m.name] === undefined) {
        void read(m.name);
      }
    }
  };

  return (
    <DataTable
      rows={hosts}
      getRowKey={(h) => h.machine_id}
      empty="A host appears here when the Cluster spec names it or its agent connects."
      onRowClick={canPlan ? expand : undefined}
      clickable={(h) => h.agent && notRan(h).length > 0}
      expanded={(h) =>
        open === h.machine_id ? <HostPlan host={h} plans={plans} /> : undefined
      }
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
        { header: "Migrations", cell: (h) => <States ms={h.migrations} /> },
        {
          header: "Note",
          cell: (h) =>
            h.note ? <Text variant="muted">{h.note}</Text> : "none",
        },
      ]}
    />
  );
}
