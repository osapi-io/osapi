import { getReconcilers } from "@/sdk/gen/reconciler-api-reconciler/reconciler-api-reconciler";
import type { ReconcilerList, ReconcilerStatus } from "@/sdk/gen/schemas";
import { useAuth } from "@/hooks/use-auth";
import { unwrap, usePolling } from "@/hooks/use-polling";

export interface ReconcilerCounts {
  total: number;
  /** Not paused and no last error: the rule of the reconcilers check. */
  healthy: number;
  errors: number;
  paused: number;
  /** The paused ones and the ones with an error, by name. */
  trouble: ReconcilerStatus[];
}

/**
 * The reconcilers of the fleet as counts, each intervalMs, or null before
 * the first answer and for a role that may not list them.
 */
export function useReconcilerCounts(intervalMs = 10000) {
  const { canCall } = useAuth();
  const { data } = usePolling(
    async (): Promise<ReconcilerCounts> => {
      const items = unwrap<ReconcilerList>(
        await getReconcilers(),
        "Failed to fetch the reconcilers",
      ).items;
      const errors = items.filter((r) => r.last_error).length;
      const paused = items.filter((r) => r.paused).length;
      const healthy = items.filter((r) => !r.last_error && !r.paused).length;
      const trouble = items.filter((r) => r.paused || r.last_error);
      return { total: items.length, healthy, errors, paused, trouble };
    },
    [],
    { enabled: canCall("GetReconcilers"), intervalMs },
  );
  return data;
}
