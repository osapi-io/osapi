import { getReconcilers } from "@/sdk/gen/reconciler-api-reconciler/reconciler-api-reconciler";
import {
  ReconcilerState,
  type ReconcilerList,
  type ReconcilerStatus,
} from "@/sdk/gen/schemas";
import { useAuth } from "@/hooks/use-auth";
import { unwrap, usePolling } from "@/hooks/use-polling";

export interface ReconcilerCounts {
  total: number;
  healthy: number;
  errors: number;
  paused: number;
  /** The paused ones and the ones with an error, by name. */
  trouble: ReconcilerStatus[];
}

/**
 * The reconcilers of the fleet as the counts of the status of each, from
 * the API, each intervalMs, or null before the first answer and for a role
 * that may not list them.
 */
export function useReconcilerCounts(intervalMs = 10000) {
  const { canCall } = useAuth();
  const { data } = usePolling(
    async (): Promise<ReconcilerCounts> => {
      const list = unwrap<ReconcilerList>(
        await getReconcilers(),
        "Failed to fetch the reconcilers",
      );
      // The API leaves out a count of 0.
      const n = (s: ReconcilerState) => list.status_counts?.[s] ?? 0;
      return {
        total: list.total_items,
        healthy: n(ReconcilerState.healthy),
        errors: n(ReconcilerState.error),
        paused: n(ReconcilerState.paused),
        trouble: list.items.filter((r) => r.status !== ReconcilerState.healthy),
      };
    },
    [],
    { enabled: canCall("GetReconcilers"), intervalMs },
  );
  return data;
}
