import { useCallback, useRef, useState } from "react";
import { Link, useLocation, useNavigate } from "react-router-dom";
import { ChevronDown, LogOut, Search } from "lucide-react";
import { features } from "@/lib/features";
import { readOnly } from "@/lib/permissions";
import { Kbd } from "@/components/ui/kbd";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dropdown } from "@/components/ui/dropdown";
import { useNavGroups } from "@/hooks/use-nav-groups";
import { useAuth } from "@/hooks/use-auth";
import { useCatalog } from "@/hooks/use-catalog";
import { useCommandRegistry, useCommands } from "@/hooks/use-commands";
import { useOutsideClick } from "@/hooks/use-outside-click";
import { unwrap, usePolling } from "@/hooks/use-polling";
import { getAgents } from "@/sdk/gen/agent-management-api-agent-operations/agent-management-api-agent-operations";
import { getReconcilers } from "@/sdk/gen/reconciler-api-reconciler/reconciler-api-reconciler";
import type { ListAgentsResponse, ReconcilerList } from "@/sdk/gen/schemas";

/**
 * UserMenu is the role of the session, with a "read only" badge for a role
 * that may change nothing. It opens the role selector, for a token of the
 * admin role, and Sign out.
 */
function UserMenu() {
  const { role, roleOverride, setRoleOverride, clearToken, tokenRoles } =
    useAuth();
  const { roles } = useCatalog();
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  const close = useCallback(() => setOpen(false), []);
  useOutsideClick(ref, close, open);

  return (
    <div
      ref={ref}
      className="relative ml-auto"
      onKeyDown={(e) => e.key === "Escape" && close()}
    >
      <button
        type="button"
        aria-haspopup="true"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className="flex items-center gap-2 rounded-full border border-border/60 py-1 pl-1 pr-3 text-body text-text-muted transition-colors hover:border-border hover:text-text"
      >
        <span
          aria-hidden
          className="grid h-6 w-6 place-items-center rounded-full bg-white/10 text-small text-text"
        >
          {role.label.charAt(0).toUpperCase()}
        </span>
        {role.label}
        {readOnly(role) && <Badge variant="pending">read only</Badge>}
        <ChevronDown aria-hidden className="h-4 w-4" />
      </button>
      {open && (
        <div className="absolute right-0 top-full z-50 mt-1 w-64 space-y-3 rounded-md border border-border/60 bg-card p-3 shadow-xl">
          {role.description && (
            <p className="text-small text-text-muted">{role.description}</p>
          )}
          {tokenRoles.includes("admin") && (
            <Dropdown
              label="View as role"
              value={roleOverride ?? ""}
              onChange={(v) => setRoleOverride(v || null)}
              placeholder="Auto (from token)"
              options={[
                { value: "", label: "Auto (from token)" },
                ...roles.map((r) => ({ value: r.name, label: r.label })),
              ]}
            />
          )}
          <Button
            variant="ghost"
            size="sm"
            className="w-full justify-start text-status-error hover:text-status-error"
            onClick={clearToken}
          >
            <LogOut aria-hidden className="h-4 w-4" />
            Sign out
          </Button>
        </div>
      )}
    </div>
  );
}

/** Navbar is the top bar: the logo, the search and the user menu. */
export function Navbar() {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const { canCall } = useAuth();
  const { sections } = useCatalog();
  const pages = useNavGroups().flatMap((g) => g.pages);

  // The palette finds each page that the role can open, each host, which
  // opens the page of its agent, each behavior and each reconciler. It reads
  // the hosts and the reconcilers only while it is open.
  const { open, setOpen } = useCommandRegistry();
  const hosts = usePolling(
    async () =>
      unwrap<ListAgentsResponse>(await getAgents(), "Failed to fetch agents")
        .items.map((a) => a.hostname)
        .sort(),
    [],
    { enabled: open && canCall("GetAgents"), intervalMs: 60000 },
  );
  const reconcilers = usePolling(
    async () =>
      unwrap<ReconcilerList>(
        await getReconcilers(),
        "Failed to fetch the reconcilers",
      ).items.map((r) => r.name),
    [],
    { enabled: open && canCall("GetReconcilers"), intervalMs: 0 },
  );
  useCommands(
    [
      ...pages
        .filter((p) => p.to !== pathname)
        .map((p) => ({
          id: `page:${p.to}`,
          name: p.label.toLowerCase(),
          description: `Go to ${p.label}`,
          category: "pages",
          action: () => void navigate(p.to),
        })),
      ...sections
        .flatMap((sec) => sec.behaviors)
        .map((b) => ({
          id: `behavior:${b.name}`,
          name: b.name,
          description: b.title,
          category: "behaviors",
          action: () => void navigate(`/behaviors/${b.name}`),
        })),
      ...(reconcilers.data ?? []).map((name) => ({
        id: `reconciler:${name}`,
        name,
        description: "Open the reconciler",
        category: "reconcilers",
        action: () => void navigate(`/reconcilers/${encodeURIComponent(name)}`),
      })),
      ...(hosts.data ?? []).map((h) => ({
        id: `host:${h}`,
        name: h,
        description: "Open the agent of the host",
        category: "hosts",
        action: () => void navigate(`/agents/${encodeURIComponent(h)}`),
      })),
    ],
    [
      pathname,
      navigate,
      sections,
      pages.map((p) => p.to).join(" "),
      hosts.data,
      reconcilers.data,
    ],
  );

  return (
    <header className="sticky top-0 z-50 flex h-14 items-center gap-4 border-b border-border bg-card px-4">
      <Link to="/" className="flex items-center">
        <img src="/logo.svg" alt="OSAPI" className="h-7 w-auto" />
      </Link>
      {features.keyboard && (
        <button
          type="button"
          onClick={() => setOpen(true)}
          title="Search pages, hosts, behaviors and reconcilers"
          className="ml-4 flex w-full max-w-sm items-center gap-2 rounded-md border border-border/60 px-3 py-1.5 text-body text-text-muted transition-colors hover:border-border hover:text-text"
        >
          <Search aria-hidden className="h-4 w-4" />
          Search
          <Kbd className="ml-auto">:</Kbd>
        </button>
      )}
      <UserMenu />
    </header>
  );
}
