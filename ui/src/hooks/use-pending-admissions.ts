import { getAdmissions } from "@/sdk/gen/admission-api-admission/admission-api-admission";
import { AdmissionState, type ListAdmissionResponse } from "@/sdk/gen/schemas";
import { useAuth } from "@/hooks/use-auth";
import { unwrap, usePolling } from "@/hooks/use-polling";

/**
 * The count of the machines that ask to join, the pending of the state
 * counts of GET /api/admission, each intervalMs, or null before the first
 * answer and for a role that may not list them.
 */
export function usePendingAdmissions(intervalMs = 10000) {
  const { canCall } = useAuth();
  const { data } = usePolling(
    async () =>
      unwrap<ListAdmissionResponse>(
        await getAdmissions({ state: AdmissionState.pending }),
        "Failed to fetch admission records",
      ).state_counts?.[AdmissionState.pending] ?? 0,
    [],
    { enabled: canCall("GetAdmissions"), intervalMs },
  );
  return data;
}
