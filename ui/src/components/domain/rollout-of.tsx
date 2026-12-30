import { unwrap, usePolling } from "@/hooks/use-polling";
import { useAuth } from "@/hooks/use-auth";
import { useStatus } from "@/hooks/use-status";
import { Text } from "@/components/ui/text";
import { TextLink } from "@/components/ui/text-link";
import type { ClusterRolloutStatus } from "@/sdk/gen/schemas";
import { getClusterRollout } from "@/sdk/gen/cluster-api-cluster/cluster-api-cluster";

/**
 * RolloutOf is the batch and the state of the host with machineID in the
 * rollout of the Cluster spec, with a link to the page of the rollout, or
 * nothing when the plan does not have it. It reads the rollout one time.
 */
export function RolloutOf({ machineID }: { machineID?: string }) {
  const { canCall } = useAuth();
  const statusColor = useStatus();
  const rollout = usePolling(
    async () =>
      unwrap<ClusterRolloutStatus>(
        await getClusterRollout(),
        "Failed to fetch the rollout",
      ),
    [],
    { enabled: canCall("GetClusterRollout") && !!machineID, intervalMs: 0 },
  );
  for (const b of rollout.data?.batches ?? []) {
    const h = b.hosts.find((x) => x.machine_id === machineID);
    if (h) {
      return (
        <span className="inline-flex flex-wrap items-center gap-x-2">
          <span>
            Batch {b.number} ·{" "}
            <Text variant={statusColor.text(h.state)}>{h.state}</Text>
          </span>
          <TextLink to="/rollout">Rollout →</TextLink>
        </span>
      );
    }
  }

  return null;
}
