import { useState } from "react";
import { useSearchParams } from "react-router-dom";
import { SecretForm } from "@/components/domain/secret-form";
import { ListPage } from "@/components/layout/list-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { ErrorBanner } from "@/components/ui/error-banner";
import { Picker } from "@/components/ui/popover";
import { SectionLabel } from "@/components/ui/section-label";
import { Time } from "@/components/ui/time";
import { useAuth } from "@/hooks/use-auth";
import { unwrap, usePolling } from "@/hooks/use-polling";
import type {
  SecretInfo,
  SecretListResponse,
  VaultInfo,
  VaultListResponse,
} from "@/sdk/gen/schemas";
import {
  getSecretVaults,
  getSecrets,
  postSecret,
  putSecret,
} from "@/sdk/gen/secret-management-api-secret-operations/secret-management-api-secret-operations";

/** The status of a key: ready when its vault answers, else unknown. */
const keyStatus = (vaults: VaultInfo[], k: SecretInfo) =>
  vaults.find((v) => v.name === k.vault)?.answers === false
    ? "unknown"
    : "ready";

/**
 * Secrets is the keys of each vault of the controller, in the shape of
 * Reconcilers: in groups by vault, with the columns of osapi client secret
 * list. A row opens the page of the key, which has its delete and its
 * timeline. The form after the table writes a value. The page calls no
 * method that answers a value, so it has none to show: only secret
 * reveal, with secret:reveal, gives one.
 */
export function Secrets() {
  const { canCall } = useAuth();
  const [params] = useSearchParams();
  const [picked, setPicked] = useState("");
  const [writeError, setWriteError] = useState<string | null>(null);

  const vaults = usePolling(
    async () =>
      unwrap<VaultListResponse>(
        await getSecretVaults(),
        "Failed to fetch the vaults",
      ).items ?? [],
    [],
    { enabled: canCall("GetSecretVaults") },
  );
  const vaultList: VaultInfo[] = vaults.data ?? [];
  const names = vaultList.map((v) => v.name).join(",");

  // The keys of each vault; a vault that fails does not hide the others.
  const keys = usePolling(
    async () => {
      const lists = await Promise.allSettled(
        vaultList.map(async (v) =>
          unwrap<SecretListResponse>(
            await getSecrets(v.name),
            `Failed to fetch the keys of vault ${v.name}`,
          ),
        ),
      );
      const failed = lists.flatMap((l) =>
        l.status === "rejected" ? [String(l.reason?.message ?? l.reason)] : [],
      );
      if (failed.length === lists.length && failed.length > 0) {
        throw new Error(failed.join("; "));
      }
      return {
        items: lists.flatMap((l) =>
          l.status === "fulfilled" ? (l.value.items ?? []) : [],
        ),
        failed,
      };
    },
    [names],
    { enabled: canCall("GetSecrets") && vaultList.length > 0 },
  );
  const all: SecretInfo[] = keys.data?.items ?? [];

  if (!canCall("GetSecretVaults")) {
    return <PermissionDenied title="Secrets" what="the vaults" />;
  }

  const vault = picked || vaultList[0]?.name || "";
  const write = async (key: string, value: string) => {
    setWriteError(null);
    // A key in the vault gets a new version; a new key is created.
    const exists = all.some((r) => r.vault === vault && r.key === key);
    const res = exists
      ? await putSecret(vault, key, { value })
      : await postSecret(vault, { key, value });
    if (res.status !== 200 && res.status !== 201) {
      setWriteError(
        (res.data as { error?: string } | undefined)?.error ??
          "Failed to write the key",
      );
      return false;
    }
    await keys.refresh();
    return true;
  };

  const status = params.get("status");
  const statusOf = (k: SecretInfo) => keyStatus(vaultList, k);
  const count = (s: string) => all.filter((k) => statusOf(k) === s).length;
  // The keys of one vault are together, so each group has one heading.
  const rows = all
    .filter((k) => !status || statusOf(k) === status)
    .sort(
      (a, b) => a.vault.localeCompare(b.vault) || a.key.localeCompare(b.key),
    );
  const inGroup = (v: string) => rows.filter((k) => k.vault === v).length;
  const writes = canCall("PostSecret") || canCall("PutSecret");

  return (
    <ListPage<SecretInfo>
      title="Secrets"
      description="The keys of the vaults of the controller. No page shows a value."
      filter={{
        options: ["ready", "unknown"]
          .map((s) => ({ value: s, count: count(s) }))
          .filter((o) => o.count > 0),
        total: all.length,
      }}
      loading={vaults.loading}
      error={vaults.error ?? keys.error ?? keys.data?.failed.join("; ")}
      onRetry={vaults.error ? vaults.refresh : keys.refresh}
      rows={rows}
      getRowKey={(k) => `${k.vault}/${k.key}`}
      status={statusOf}
      statusTitle={(k) =>
        statusOf(k) === "unknown"
          ? `Vault ${k.vault} does not answer`
          : undefined
      }
      nameHeader="Key"
      name={(k) => (
        <>
          {k.key}{" "}
          <span className="text-small font-normal text-text-muted">
            version {k.version}
          </span>
        </>
      )}
      to={(k) =>
        `/secrets/${encodeURIComponent(k.vault)}/${encodeURIComponent(k.key)}`
      }
      group={(k) => `${k.vault} · ${inGroup(k.vault)}`}
      empty={
        vaultList.length === 0
          ? "A vault keeps the secrets, such as a password, that a request names by reference. The controller has no vault: add one under controller.secrets.vaults."
          : writes
            ? "No vault has a key. Write a value below, and a request names it by its reference."
            : "No vault has a key. osapi client secret create writes one."
      }
      columns={[
        {
          header: "Changed",
          cell: (k) => <Time value={k.changed} />,
        },
        { header: "By", cell: (k) => k.by || "-" },
      ]}
    >
      {vaultList.length > 0 && writes && (
        <section className="mt-8">
          <SectionLabel>Write a value</SectionLabel>
          {writeError && <ErrorBanner message={writeError} className="mb-4" />}
          <div className="flex flex-wrap items-end gap-3">
            <Picker
              id="secret-vault"
              label="Vault"
              value={vault}
              onChange={setPicked}
              placeholder="Pick a vault"
              className="w-48"
              options={vaultList.map((v) => ({
                value: v.name,
                meta: v.answers ? v.type : `${v.type}, does not answer`,
              }))}
            />
            <div className="min-w-0 flex-1">
              <SecretForm key={vault} onWrite={write} />
            </div>
          </div>
        </section>
      )}
    </ListPage>
  );
}
