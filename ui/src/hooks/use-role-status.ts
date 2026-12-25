import { useAuth } from "@/hooks/use-auth";
import type { RoleDefinition } from "@/lib/permissions";

/** The status of a role: active when the session has it, else available. */
export function useRoleStatus() {
  const { role, tokenRoles } = useAuth();
  return (r: RoleDefinition) =>
    (tokenRoles.length > 0 ? tokenRoles.includes(r.name) : r.name === role.name)
      ? "active"
      : "available";
}
