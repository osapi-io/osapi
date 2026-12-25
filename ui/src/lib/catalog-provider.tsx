import { useCallback, useEffect, useState, type ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { ErrorBanner } from "@/components/ui/error-banner";
import { useSession } from "@/hooks/use-session";
import { unwrap } from "@/hooks/use-polling";
import { CatalogContext } from "@/lib/catalog-context";
import { buildIndex, type CatalogIndex } from "@/lib/catalog-index";
import { getCatalog } from "@/sdk/gen/catalog-api-catalog/catalog-api-catalog";
import type { CatalogResponse } from "@/sdk/gen/schemas";

/**
 * CatalogProvider loads the catalog once after sign-in, from
 * GET /api/catalog, and shows its children only when it has it. Until then
 * it shows the navigation bar and the shape of a page. When the load fails, such as a role without
 * catalog:read, it shows why, with a retry and a sign out.
 */
export function CatalogProvider({ children }: { children: ReactNode }) {
  const { clearToken } = useSession();
  const [index, setIndex] = useState<CatalogIndex | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    let live = true;
    getCatalog()
      .then((res) => unwrap<CatalogResponse>(res, "Failed to load the catalog"))
      .then((catalog) => {
        if (live) setIndex(buildIndex(catalog));
      })
      .catch((err: unknown) => {
        if (live) {
          setError(err instanceof Error ? err.message : String(err));
        }
      });
    return () => {
      live = false;
    };
  }, [attempt]);

  const retry = useCallback(() => {
    setError(null);
    setAttempt((n) => n + 1);
  }, []);

  if (error) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-background">
        <div className="w-full max-w-md space-y-4 px-6">
          <ErrorBanner message={`Could not load the catalog: ${error}`} />
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={clearToken}>
              Sign out
            </Button>
            <Button onClick={retry}>Retry</Button>
          </div>
        </div>
      </div>
    );
  }

  if (!index) {
    return <LoadingShell />;
  }

  return (
    <CatalogContext.Provider value={index}>{children}</CatalogContext.Provider>
  );
}

// A block of the page that is not there yet.
function Bone({ className }: { className: string }) {
  return (
    <div
      className={`animate-pulse rounded-lg bg-white/5 motion-reduce:animate-none ${className}`}
    />
  );
}

// LoadingShell is the frame of each page while the catalog loads: the
// navigation bar and the shape of a page. Thus a reload does not show an
// empty screen.
function LoadingShell() {
  return (
    <div className="min-h-screen bg-background">
      <nav className="sticky top-0 z-50 flex h-16 items-center border-b border-border bg-card px-6">
        <img src="/logo.svg" alt="OSAPI" className="mr-8 h-8 w-auto" />
        <div className="flex gap-6">
          <Bone className="h-5 w-24" />
          <Bone className="h-5 w-24" />
          <Bone className="h-5 w-20" />
        </div>
      </nav>
      <main aria-busy="true" className="mx-auto max-w-7xl space-y-4 px-6 py-8">
        <span className="sr-only">Loading</span>
        <Bone className="h-9 w-56" />
        <Bone className="h-5 w-80" />
        <div className="grid grid-cols-2 gap-3 pt-2 lg:grid-cols-5">
          {[1, 2, 3, 4, 5].map((n) => (
            <Bone key={n} className="h-24" />
          ))}
        </div>
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {[1, 2, 3].map((n) => (
            <Bone key={n} className="h-48" />
          ))}
        </div>
      </main>
    </div>
  );
}
