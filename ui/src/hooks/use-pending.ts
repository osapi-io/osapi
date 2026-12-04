import { getNodePending } from "@/sdk/gen/pending-api-pending-operations/pending-api-pending-operations";
import type {
  PendingCollectionResponse,
  PendingEntry,
} from "@/sdk/gen/schemas";
import { useAuth } from "@/hooks/use-auth";
import { unwrap, usePolling } from "@/hooks/use-polling";

/** The pending changes of each host, each intervalMs. */
export function usePending(intervalMs = 5000) {
  const { canCall } = useAuth();
  const { data, error } = usePolling(
    async () =>
      unwrap<PendingCollectionResponse>(
        await getNodePending("_all"),
        "Failed to fetch the pending changes",
      ).results,
    [],
    { enabled: canCall("GetNodePending"), intervalMs },
  );
  const rows = data ?? [];
  /** The pending changes of the host; a host with none answers a row with no job. */
  const find = (hostname?: string): PendingEntry[] =>
    rows.filter((r) => r.hostname === hostname && !!r.job);
  return { rows, find, error };
}
