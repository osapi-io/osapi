import { useState, useSyncExternalStore } from "react";
import { Link, useLocation } from "react-router-dom";
import { ChevronsLeft, ChevronsRight } from "lucide-react";
import { cn } from "@/lib/cn";
import { useNavGroups } from "@/hooks/use-nav-groups";
import { useHealth } from "@/hooks/use-health";
import { usePendingAdmissions } from "@/hooks/use-pending-admissions";
import { useReconcilerCounts } from "@/hooks/use-reconciler-counts";

/** Whether the page at pathname is the page of the link, or under it. */
function isActive(to: string, pathname: string): boolean {
  if (to === "/") return pathname === "/";
  // A behavior's page is under Behaviors, and a job under Jobs.
  return pathname === to || pathname.startsWith(`${to}/`);
}

const COLLAPSED_KEY = "osapi.sidebar.collapsed";
const NARROW = "(max-width: 1023px)";

/** Whether the window is narrower than 1024px, as it changes. */
function useNarrow() {
  return useSyncExternalStore(
    (onChange) => {
      const q = window.matchMedia(NARROW);
      q.addEventListener("change", onChange);
      return () => q.removeEventListener("change", onChange);
    },
    () => window.matchMedia(NARROW).matches,
  );
}

type Tone = "warn" | "error";

/** The count of a link that needs a person, and its color. */
function useBadges(): Record<string, { n: number; tone: Tone } | undefined> {
  const pending = usePendingAdmissions();
  const failed = useHealth().data?.jobs?.failed;
  const recs = useReconcilerCounts();
  const recBad = recs ? recs.errors || recs.paused : 0;
  return {
    "/admission": pending ? { n: pending, tone: "warn" } : undefined,
    "/jobs": failed ? { n: failed, tone: "error" } : undefined,
    "/reconcilers": recBad
      ? { n: recBad, tone: recs?.errors ? "error" : "warn" }
      : undefined,
  };
}

const toneClass: Record<Tone, string> = {
  warn: "bg-status-pending/15 text-status-pending",
  error: "bg-status-error/15 text-status-error",
};
const dotClass: Record<Tone, string> = {
  warn: "bg-status-pending",
  error: "bg-status-error",
};

/**
 * Sidebar is the navigation: the pages in groups by task, each only for a
 * role that may open it. It folds to icons on request, kept in local
 * storage, and always below 1024px.
 */
export function Sidebar() {
  const { pathname } = useLocation();
  const groups = useNavGroups();
  const badges = useBadges();
  const narrow = useNarrow();
  const [collapsed, setCollapsed] = useState(
    () => localStorage.getItem(COLLAPSED_KEY) === "1",
  );
  const compact = narrow || collapsed;
  const toggle = () => {
    localStorage.setItem(COLLAPSED_KEY, collapsed ? "0" : "1");
    setCollapsed(!collapsed);
  };

  return (
    <nav
      aria-label="Pages"
      className={cn(
        "sticky top-14 flex h-[calc(100vh-3.5rem)] shrink-0 flex-col overflow-y-auto border-r border-border bg-card px-2 py-3",
        compact ? "w-14" : "w-54",
      )}
    >
      {groups.map((g, i) => (
        <div key={g.label}>
          {compact ? (
            i > 0 && <hr className="mx-1 my-2 border-border" />
          ) : (
            <p
              className={cn(
                "px-2.5 pb-1 text-small uppercase tracking-wider text-text-muted",
                i > 0 && "pt-4",
              )}
            >
              {g.label}
            </p>
          )}
          {g.pages.map((p) => {
            const active = isActive(p.to, pathname);
            const badge = badges[p.to];
            return (
              <Link
                key={p.to}
                to={p.to}
                title={compact ? p.label : undefined}
                aria-current={active ? "page" : undefined}
                className={cn(
                  "relative flex items-center gap-2.5 rounded-md px-2.5 py-1.5 text-body transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent-light",
                  active
                    ? "bg-heading-1/10 text-heading-1"
                    : "text-text hover:bg-white/5",
                )}
              >
                <p.icon
                  aria-hidden
                  className={cn(
                    "h-4 w-4 shrink-0",
                    !active && "text-text-muted",
                  )}
                />
                <span className={cn(compact && "sr-only")}>{p.label}</span>
                {badge &&
                  (compact ? (
                    <span
                      className={cn(
                        "absolute right-1.5 top-1 h-2 w-2 rounded-full",
                        dotClass[badge.tone],
                      )}
                    >
                      <span className="sr-only">{badge.n}</span>
                    </span>
                  ) : (
                    <span
                      className={cn(
                        "ml-auto rounded-full px-1.5 text-small",
                        toneClass[badge.tone],
                      )}
                    >
                      {badge.n}
                    </span>
                  ))}
              </Link>
            );
          })}
        </div>
      ))}
      {!narrow && (
        <button
          type="button"
          onClick={toggle}
          aria-label={
            collapsed ? "Expand the side bar" : "Collapse the side bar"
          }
          title={collapsed ? "Expand" : undefined}
          className="mt-auto flex items-center gap-2 rounded-md px-2.5 py-1.5 text-small text-text-muted transition-colors hover:bg-white/5 hover:text-text"
        >
          {collapsed ? (
            <ChevronsRight aria-hidden className="h-4 w-4" />
          ) : (
            <>
              <ChevronsLeft aria-hidden className="h-4 w-4" />
              Collapse
            </>
          )}
        </button>
      )}
    </nav>
  );
}
