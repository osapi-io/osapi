import { useParams } from "react-router-dom";
import { DetailPage } from "@/components/layout/detail-page";
import { DataTable } from "@/components/ui/data-table";
import { useCatalog } from "@/hooks/use-catalog";
import { useRoleStatus } from "@/hooks/use-role-status";

/**
 * RolePage is one role at /roles/<name>, from the catalog: each of its
 * permissions in groups by resource, with the steps of a plan that need
 * it, then Raw.
 */
export function RolePage() {
  const { name = "" } = useParams();
  const { roles, steps } = useCatalog();
  const statusOf = useRoleStatus();
  const role = roles.find((r) => r.name === name);

  const perms = [...(role?.permissions ?? [])].sort();
  const rows = perms.map((perm) => ({
    perm,
    resource: perm.split(":")[0],
    steps: steps.filter((d) => d.permission === perm).map((d) => d.run),
  }));

  return (
    <DetailPage
      parent={{ label: "Roles", to: "/roles" }}
      title={role?.label ?? name}
      status={role && statusOf(role)}
      subtitle={role?.description}
      error={role ? null : `The catalog has no role ${name}.`}
      raw={role && { ...role, permissions: perms }}
      tabs={
        role
          ? [
              {
                id: "permissions",
                label: "Permissions",
                count: perms.length,
                content: (
                  <DataTable
                    rows={rows}
                    getRowKey={(r) => r.perm}
                    group={(r) => r.resource}
                    empty="The role has no permission."
                    columns={[
                      {
                        header: "Permission",
                        cell: (r) => (
                          <span className="font-mono text-code">{r.perm}</span>
                        ),
                      },
                      {
                        header: "Steps that need it",
                        cell: (r) => (
                          <span className="font-mono text-code text-text-muted">
                            {r.steps.join(", ") || "-"}
                          </span>
                        ),
                      },
                    ]}
                  />
                ),
              },
            ]
          : []
      }
    />
  );
}
