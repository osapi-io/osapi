import { getAdmissions } from "@/sdk/gen/admission-api-admission/admission-api-admission";
import { AdmissionState } from "@/sdk/gen/schemas";
import { useAuth } from "@/hooks/use-auth";
import { unwrap, usePolling } from "@/hooks/use-polling";

/**
 * The count of the machines that ask to join, each intervalMs, or null
 * before the first answer and for a role that may not list them.
 */
export function usePendingAdmissions(intervalMs = 10000) {
  const { canCall } = useAuth();
  const { data } = usePolling(
    async () =>
      (
        unwrap<{ items?: unknown[] }>(
          await getAdmissions({ state: AdmissionState.pending }),
          "Failed to fetch admission records",
        ).items ?? []
      ).length,
    [],
    { enabled: canCall("GetAdmissions"), intervalMs },
  );
  return data;
}
