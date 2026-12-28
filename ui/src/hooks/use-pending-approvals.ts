import { listExtensionApprovals } from "@/sdk/gen/extension-api-extension/extension-api-extension";
import {
  ExtensionApprovalState,
  type ExtensionApprovalList,
} from "@/sdk/gen/schemas";
import { useAuth } from "@/hooks/use-auth";
import { unwrap, usePolling } from "@/hooks/use-polling";

/**
 * The count of the modules of extensions that wait for an approval, the
 * pending of the state counts of GET /api/extension/approval, each
 * intervalMs, or null before the first answer and for a role that may not
 * list them.
 */
export function usePendingApprovals(intervalMs = 10000) {
  const { canCall } = useAuth();
  const { data } = usePolling(
    async () =>
      unwrap<ExtensionApprovalList>(
        await listExtensionApprovals({ state: ExtensionApprovalState.pending }),
        "Failed to fetch the approval list",
      ).state_counts?.[ExtensionApprovalState.pending] ?? 0,
    [],
    { enabled: canCall("ListExtensionApprovals"), intervalMs },
  );
  return data;
}
