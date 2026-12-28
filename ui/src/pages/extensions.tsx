import { useState } from "react";
import { unwrap, usePolling } from "@/hooks/use-polling";
import { useAuth } from "@/hooks/use-auth";
import { useCatalog } from "@/hooks/use-catalog";
import { ListPage } from "@/components/layout/list-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import {
  ExtensionDisable,
  type DisableTarget,
} from "@/components/domain/extension-disable";
import { ExtensionApprovalCard } from "@/components/domain/extension-approval-card";
import { ActionMenu } from "@/components/ui/action-menu";
import { ErrorBanner } from "@/components/ui/error-banner";
import { SectionLabel } from "@/components/ui/section-label";
import { Text } from "@/components/ui/text";
import { TextLink } from "@/components/ui/text-link";
import { Time } from "@/components/ui/time";
import { partOf } from "@/lib/extension";
import {
  ExtensionApprovalState,
  type ExtensionApprovalList,
  type FleetExtension,
  type FleetExtensionList,
} from "@/sdk/gen/schemas";
import {
  enableExtension,
  getExtensions,
  listExtensionApprovals,
} from "@/sdk/gen/extension-api-extension/extension-api-extension";

const dash = <span className="text-text-muted">-</span>;

/** Links, each one to its page, that do not open the row. */
function Links({ names, to }: { names?: string[]; to: (n: string) => string }) {
  if (!names?.length) return dash;
  return (
    <span
      className="flex flex-wrap gap-x-2"
      onClick={(e) => e.stopPropagation()}
    >
      {names.map((n) => (
        <TextLink key={n} to={to(n)} className="font-mono">
          {n}
        </TextLink>
      ))}
    </span>
  );
}

/**
 * Extensions is the extensions of the fleet, as osapi client extension list
 * prints them: one row for each version of each extension, with its source,
 * its hash, the hosts and the controllers at it, and its entry on the deny
 * list. A row opens the part in the catalog. An admin disables a version or
 * each version with a reason, and enables it again. Above the list, each
 * module that waits for an approval has a card with the powers that its
 * extensions declare, which an admin approves or denies.
 */
export function Extensions() {
  const { canCall } = useAuth();
  const catalog = useCatalog();
  const [disabling, setDisabling] = useState<DisableTarget | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);

  const list = usePolling(
    async () =>
      unwrap<FleetExtensionList>(
        await getExtensions(),
        "Failed to fetch the extensions",
      ),
    [],
    { enabled: canCall("GetExtensions") },
  );

  const pending = usePolling(
    async () =>
      unwrap<ExtensionApprovalList>(
        await listExtensionApprovals({ state: ExtensionApprovalState.pending }),
        "Failed to fetch the approval list",
      ),
    [],
    { enabled: canCall("ListExtensionApprovals") },
  );

  if (!canCall("GetExtensions")) {
    return <PermissionDenied title="Extensions" what="the extensions" />;
  }

  const enable = async (e: FleetExtension) => {
    setActionError(null);
    try {
      const res = await enableExtension(e.name, {
        ...(e.disabled?.version ? { version: e.disabled.version } : {}),
      });
      if (res.status >= 300) {
        setActionError(
          (res.data as { error?: string } | undefined)?.error ??
            "Failed to enable the extension",
        );
        return;
      }
      await list.refresh();
    } catch (err) {
      setActionError(
        err instanceof Error ? err.message : "Failed to enable the extension",
      );
    }
  };

  const canDisable = canCall("DisableExtension");
  const canEnable = canCall("EnableExtension");
  const actions = (e: FleetExtension) =>
    e.disabled
      ? canEnable
        ? [{ label: "Enable", onSelect: () => enable(e) }]
        : []
      : canDisable
        ? [
            {
              label: `Disable ${e.module_version}`,
              danger: true,
              onSelect: () =>
                setDisabling({ name: e.name, version: e.module_version }),
            },
            {
              label: "Disable each version",
              danger: true,
              onSelect: () => setDisabling({ name: e.name }),
            },
          ]
        : [];

  return (
    <>
      <ListPage<FleetExtension>
        title="Extensions"
        description="The extensions of the fleet: each version of each one, with the hosts that have it."
        notice={
          <>
            {actionError && (
              <ErrorBanner message={actionError} className="mb-4" />
            )}
            {pending.error && (
              <ErrorBanner message={pending.error} className="mb-4" />
            )}
            {(pending.data?.items.length ?? 0) > 0 && (
              <section className="mb-6" aria-label="Waiting for approval">
                <SectionLabel>Waiting for approval</SectionLabel>
                <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
                  {pending.data!.items.map((a) => (
                    <ExtensionApprovalCard
                      key={a.id}
                      entry={a}
                      canDecide={canCall("ApproveExtension")}
                      onRefresh={() => {
                        void pending.refresh();
                        void list.refresh();
                      }}
                    />
                  ))}
                </div>
              </section>
            )}
          </>
        }
        loading={list.loading}
        error={list.error}
        onRetry={list.refresh}
        rows={list.data?.items ?? []}
        getRowKey={(e) => `${e.name}@${e.module_version}`}
        status={(e) => (e.disabled ? "disabled" : "enabled")}
        statusTitle={(e) => e.disabled?.reason}
        name={(e) => (
          <>
            {e.name}{" "}
            <span className="text-small font-normal text-text-muted">
              {e.kind}
            </span>
          </>
        )}
        to={(e) => partOf(e, catalog)}
        empty="No agent and no controller has an extension."
        columns={[
          {
            header: "Source",
            cell: (e) => (
              <span>
                {e.vendor}{" "}
                <Text variant="mono" className="text-text-muted">
                  {e.module || "-"}
                </Text>
              </span>
            ),
          },
          { header: "Version", cell: (e) => e.module_version || dash },
          {
            header: "Sum",
            cell: (e) => <span title={e.sum}>{e.sum_status}</span>,
          },
          {
            header: "Hosts",
            cell: (e) => (
              <Links
                names={e.hosts}
                to={(h) => `/agents/${encodeURIComponent(h)}`}
              />
            ),
          },
          {
            header: "Controllers",
            cell: (e) => (
              <Links
                names={e.controllers}
                to={(h) => `/controller/${encodeURIComponent(h)}`}
              />
            ),
          },
          {
            header: "Disabled",
            cell: (e) =>
              e.disabled ? (
                <span className="text-small">
                  {e.disabled.version || "each version"} by {e.disabled.by},{" "}
                  <Time value={e.disabled.at} />: {e.disabled.reason}
                </span>
              ) : (
                dash
              ),
          },
          ...(canDisable || canEnable
            ? [
                {
                  header: "Actions",
                  cell: (e: FleetExtension) => {
                    const items = actions(e);
                    return items.length > 0 ? (
                      // The menu acts on the extension; it does not open it.
                      <span onClick={(ev) => ev.stopPropagation()}>
                        <ActionMenu
                          label={`Actions for ${e.name} ${e.module_version}`}
                          items={items}
                        />
                      </span>
                    ) : null;
                  },
                },
              ]
            : []),
        ]}
      />
      <ExtensionDisable
        target={disabling}
        onClose={() => setDisabling(null)}
        onDisabled={() => {
          setDisabling(null);
          void list.refresh();
        }}
      />
    </>
  );
}
