import { useMemo } from "react";
import { getAdmissions } from "@/sdk/gen/admission-api-admission/admission-api-admission";
import { getAgents } from "@/sdk/gen/agent-management-api-agent-operations/agent-management-api-agent-operations";
import type {
  Admission,
  AgentInfo,
  ListAdmissionResponse,
  ListAgentsResponse,
} from "@/sdk/gen/schemas";
import { useAuth } from "@/hooks/use-auth";
import { unwrap, usePolling } from "@/hooks/use-polling";

/** The hostname of each machine ID that the agents and admission know. */
export type Hostnames = ReadonlyMap<string, string>;

/**
 * The map from the machine ID to the hostname. An admission record gives the
 * name of a host that is not active; an agent gives the name that it runs
 * under now, so the agent wins.
 */
export function hostnameMap(
  agents: Pick<AgentInfo, "machine_id" | "hostname">[],
  admissions: Pick<Admission, "machine_id" | "hostname">[],
): Hostnames {
  const names = new Map<string, string>();
  for (const a of admissions) names.set(a.machine_id, a.hostname);
  for (const a of agents) if (a.machine_id) names.set(a.machine_id, a.hostname);
  return names;
}

/**
 * The hostname of id, when id is a machine ID or ends with one after a
 * dot, a slash or a colon, as some reconciler keys do. Else undefined.
 */
export function hostnameOf(names: Hostnames, id: string): string | undefined {
  const name = names.get(id);
  if (name !== undefined) return name;
  const last = id.slice(id.search(/[^./:]*$/));
  const tail = names.get(last);
  return tail === undefined ? undefined : id.slice(0, -last.length) + tail;
}

/**
 * The hostnames of the machine IDs, from GET /api/agent and GET
 * /api/admission, each under canCall, read one time and again each minute.
 * hosts is the hostname of each agent, in order. enabled false reads
 * nothing, as for a palette that is closed.
 */
export function useHostnames(enabled = true) {
  const { canCall } = useAuth();
  const agents = usePolling(
    async () =>
      unwrap<ListAgentsResponse>(await getAgents(), "Failed to fetch agents")
        .items,
    [],
    { enabled: enabled && canCall("GetAgents"), intervalMs: 60000 },
  );
  const admissions = usePolling(
    async () =>
      unwrap<ListAdmissionResponse>(
        await getAdmissions(),
        "Failed to fetch admission records",
      ).items,
    [],
    { enabled: enabled && canCall("GetAdmissions"), intervalMs: 60000 },
  );
  return useMemo(() => {
    const list = agents.data ?? [];
    return {
      names: hostnameMap(list, admissions.data ?? []),
      hosts: list.map((a) => a.hostname).sort(),
    };
  }, [agents.data, admissions.data]);
}
