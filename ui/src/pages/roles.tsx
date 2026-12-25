import { useSearchParams } from "react-router-dom";
import { ListPage } from "@/components/layout/list-page";
import { Card } from "@/components/ui/card";
import { useAuth } from "@/hooks/use-auth";
import { useCatalog } from "@/hooks/use-catalog";
import { useRoleStatus } from "@/hooks/use-role-status";
import { useVimScroll } from "@/hooks/use-vim-scroll";
import type { RoleDefinition } from "@/lib/permissions";

/**
 * Roles is each role of osapi from the catalog, in the shape of
 * Reconcilers: Active for a role of the session, then the role, what it is
 * for and how many permissions it has. A row opens the page of the role,
 * with each of its permissions. It calls no API of its own.
 */
export function Roles() {
  useVimScroll();
  const { role, tokenRoles, tokenTargets } = useAuth();
  const { roles } = useCatalog();
  const [params] = useSearchParams();
  const statusOf = useRoleStatus();

  const status = params.get("status");
  const count = (s: string) => roles.filter((r) => statusOf(r) === s).length;
  const rows = roles.filter((r) => !status || statusOf(r) === status);

  return (
    <ListPage<RoleDefinition>
      title="Roles"
      description="The roles of osapi and what each may do. A token names its roles."
      notice={
        <Card className="mb-4 px-4 py-3">
          <h2 className="text-body font-semibold text-text">Your session</h2>
          <p className="mt-1 text-body text-text-muted">
            The role {role.label}, with {role.permissions.size}{" "}
            {role.permissions.size === 1 ? "permission" : "permissions"}
            {tokenRoles.length > 0 &&
              `, from the token roles ${tokenRoles.join(", ")}, on ${
                tokenTargets.length > 0 ? tokenTargets.join(", ") : "each host"
              }`}
            .
          </p>
        </Card>
      }
      filter={{
        options: ["active", "available"].map((s) => ({
          value: s,
          count: count(s),
        })),
        total: roles.length,
      }}
      rows={rows}
      getRowKey={(r) => r.name}
      status={statusOf}
      nameHeader="Role"
      name={(r) => r.label}
      to={(r) => `/roles/${encodeURIComponent(r.name)}`}
      empty="The catalog has no role."
      columns={[
        { header: "Description", cell: (r) => r.description },
        { header: "Permissions", cell: (r) => r.permissions.size },
      ]}
    />
  );
}
