import { useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { Timeline } from "@/components/domain/timeline";
import { DetailPage } from "@/components/layout/detail-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { ActionButtons } from "@/components/ui/action-buttons";
import { KVList } from "@/components/ui/kv-list";
import { Time } from "@/components/ui/time";
import { useAuditTimeline } from "@/hooks/use-audit-timeline";
import { useAuth } from "@/hooks/use-auth";
import { unwrap, usePolling } from "@/hooks/use-polling";
import type { SecretInfo, VaultListResponse } from "@/sdk/gen/schemas";
import {
  deleteSecret,
  getSecret,
  getSecretVaults,
} from "@/sdk/gen/secret-management-api-secret-operations/secret-management-api-secret-operations";

/**
 * SecretPage is one key of a vault at /secrets/<vault>/<key>: its version,
 * when and by whom it changed, and what people did to it, never its value.
 * Delete asks first, and shows only to a role that may delete.
 */
export function SecretPage() {
  const { vault = "", key = "" } = useParams();
  const navigate = useNavigate();
  const { canCall } = useAuth();
  const [actionError, setActionError] = useState<string | null>(null);

  const secret = usePolling(
    async () =>
      unwrap<SecretInfo>(
        await getSecret(vault, key),
        "Failed to fetch the key",
      ),
    [vault, key],
    { enabled: canCall("GetSecret") },
  );
  const vaults = usePolling(
    async () =>
      unwrap<VaultListResponse>(
        await getSecretVaults(),
        "Failed to fetch the vaults",
      ).items ?? [],
    [],
    { enabled: canCall("GetSecretVaults"), intervalMs: 0 },
  );
  // shortcut: the audit log filters by path, so a write that creates the
  // key, POST /api/secret/<vault>, is not a line; and a key whose name
  // starts with this one adds its lines too. Read GET /api/timeline when it
  // has a filter of a secret.
  const history = useAuditTimeline(`secret/${vault}/${key}`);

  if (!canCall("GetSecret")) {
    return <PermissionDenied title="Secret" what="the keys of the vaults" />;
  }

  const s = secret.data;
  const v = vaults.data?.find((x) => x.name === vault);
  const remove = async () => {
    setActionError(null);
    const res = await deleteSecret(vault, key);
    if (res.status !== 204) {
      setActionError(
        (res.data as { error?: string } | undefined)?.error ??
          "Failed to delete the key",
      );
      return;
    }
    void navigate("/secrets");
  };

  return (
    <DetailPage
      parent={{ label: "Secrets", to: "/secrets" }}
      title={key}
      status={v ? (v.answers ? "ready" : "unknown") : undefined}
      subtitle={
        s && (
          <span className="flex flex-wrap items-center gap-x-2">
            vault {vault} · version {s.version}
            {s.changed && (
              <>
                · <Time value={s.changed} />
              </>
            )}
            {s.by && <>· by {s.by}</>}
          </span>
        )
      }
      actions={
        canCall("DeleteSecret") && (
          <ActionButtons
            actions={[
              {
                label: "Delete",
                danger: true,
                onSelect: remove,
                confirm: {
                  title: "Delete key",
                  message: (
                    <>
                      Delete key <span className="font-mono">{key}</span> from
                      vault <span className="font-mono">{vault}</span>? A
                      request that uses its reference then fails.
                    </>
                  ),
                  confirmLabel: "Delete",
                },
              },
            ]}
          />
        )
      }
      loading={secret.loading}
      error={secret.error}
      onRetry={secret.refresh}
      actionError={actionError}
      raw={s}
      tabs={
        s
          ? [
              {
                id: "overview",
                label: "Overview",
                content: (
                  <KVList
                    pairs={[
                      ["Key", key],
                      ["Vault", v ? `${vault} (${v.type})` : vault],
                      [
                        "Targets",
                        v?.targets.length ? v.targets.join(", ") : "each host",
                      ],
                      ["Version", String(s.version)],
                      ["Changed", <Time key="changed" value={s.changed} />],
                      ["By", s.by || "-"],
                    ]}
                  />
                ),
              },
              {
                id: "timeline",
                label: "Timeline",
                content: (
                  <Timeline
                    items={history.items}
                    error={history.error}
                    caption="The writes and the deletes of this key, from the audit log"
                    empty="No events yet"
                  />
                ),
              },
            ]
          : []
      }
    />
  );
}
