import { getAgents } from "@/sdk/gen/agent-management-api-agent-operations/agent-management-api-agent-operations";
import type { AgentInfo, ListAgentsResponse } from "@/sdk/gen/schemas";
import { useAuth } from "@/hooks/use-auth";
import { unwrap, usePolling } from "@/hooks/use-polling";

export type { AgentInfo };

/** The agents of the fleet, by hostname, each intervalMs. */
export function useAgents(intervalMs = 10000) {
  const { canCall } = useAuth();
  const { data, error, loading, refresh } = usePolling(
    async () => {
      const body = unwrap<ListAgentsResponse>(
        await getAgents(),
        "Failed to fetch agents",
      );
      // The registry gives no stable order, so the cards would swap places
      // on each poll.
      return [...body.items].sort((a, b) =>
        a.hostname.localeCompare(b.hostname),
      );
    },
    [],
    { enabled: canCall("GetAgents"), intervalMs },
  );
  return { agents: data ?? [], error, loading, refresh };
}

/**
 * The agents that a job to each target reaches, by the controller's rule of
 * the job routing: group:web takes group=web.dev too. Each intervalMs.
 */
export function useTargetAgents(
  targets: readonly string[],
  intervalMs = 30000,
): Readonly<Record<string, AgentInfo[]>> {
  const { canCall } = useAuth();
  const { data } = usePolling(
    async () => {
      const lists = await Promise.all(
        targets.map(
          async (target) =>
            unwrap<ListAgentsResponse>(
              await getAgents({ target }),
              "Failed to fetch agents",
            ).items,
        ),
      );
      return Object.fromEntries(targets.map((t, i) => [t, lists[i]]));
    },
    [targets.join("\n")],
    { enabled: canCall("GetAgents") && targets.length > 0, intervalMs },
  );
  return data ?? {};
}
