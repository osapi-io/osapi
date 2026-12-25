import { listPKICerts } from "@/sdk/gen/pki-api-pki-operations/pki-api-pki-operations";
import type { PKICertList } from "@/sdk/gen/schemas";
import { useAuth } from "@/hooks/use-auth";
import { unwrap, usePolling } from "@/hooks/use-polling";

/**
 * The certificates of the fleet, or of hostname, each intervalMs: the first
 * to expire first, with the counts by expiry and the one that expires
 * first, as the API gives them.
 */
export function useCerts(hostname?: string, intervalMs = 60000) {
  const { canCall } = useAuth();
  const { data, error } = usePolling(
    async () =>
      unwrap<PKICertList>(
        await listPKICerts(hostname ? { hostname } : undefined),
        "Failed to fetch the certificates",
      ),
    [hostname],
    { enabled: canCall("ListPKICerts"), intervalMs },
  );
  return {
    certs: data?.items ?? [],
    counts: data?.expiry_counts,
    soonest: data?.soonest,
    error,
  };
}
