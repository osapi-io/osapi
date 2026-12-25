import { useState, type ReactNode } from "react";
import { ChevronRight } from "lucide-react";
import { ContentArea } from "@/components/layout/content-area";
import { ErrorBanner } from "@/components/ui/error-banner";
import { RawView } from "@/components/ui/raw-view";
import { Spinner } from "@/components/ui/spinner";
import { StatusBadge } from "@/components/ui/status-badge";
import { Tabs } from "@/components/ui/tabs";
import { TextLink } from "@/components/ui/text-link";

interface DetailTab {
  id: string;
  label: string;
  count?: number;
  content: ReactNode;
}

interface DetailPageProps {
  /** The list of the thing, the first part of the breadcrumb. */
  parent: { label: string; to: string };
  title: string;
  status?: string;
  /** One line under the title, such as the kind and where it runs. */
  subtitle?: ReactNode;
  /** The actions of a role that may use them, at the right of the title. */
  actions?: ReactNode;
  /** Overview first; Raw comes last, from raw. */
  tabs: DetailTab[];
  /** The answer of the API, read only, as the Raw tab. */
  raw?: unknown;
  loading?: boolean;
  error?: string | null;
  onRetry?: () => void;
  /** The refusal of an action. */
  actionError?: string | null;
}

/**
 * DetailPage is the page of one thing: a breadcrumb, the title with its
 * status and the actions, then the tabs, Overview first and Raw last.
 */
export function DetailPage(p: DetailPageProps) {
  const tabs: DetailTab[] = [
    ...p.tabs,
    ...(p.raw != null
      ? [{ id: "raw", label: "Raw", content: <RawView value={p.raw} /> }]
      : []),
  ];
  // Overview until a person picks a tab, also when the tabs come after a read.
  const [tab, setTab] = useState<string | null>(null);
  const shown = tabs.find((t) => t.id === tab) ?? tabs[0];

  return (
    <ContentArea>
      <nav
        aria-label="Breadcrumb"
        className="mb-3 flex items-center gap-1 text-body text-text-muted"
      >
        <TextLink to={p.parent.to} arrow={false}>
          {p.parent.label}
        </TextLink>
        <ChevronRight aria-hidden className="h-3.5 w-3.5" />
        <span className="truncate text-text">{p.title}</span>
      </nav>
      <div className="mb-6 flex flex-wrap items-start gap-3">
        <div className="min-w-0">
          <div className="flex items-center gap-3">
            <h1 className="truncate text-title text-text">{p.title}</h1>
            {p.status && <StatusBadge status={p.status} />}
          </div>
          {p.subtitle && (
            <div className="mt-1 text-body text-text-muted">{p.subtitle}</div>
          )}
        </div>
        {p.actions && (
          <div className="ml-auto flex items-center gap-2">{p.actions}</div>
        )}
      </div>

      {p.error && (
        <ErrorBanner message={p.error} className="mb-4" onRetry={p.onRetry} />
      )}
      {p.actionError && (
        <ErrorBanner message={p.actionError} className="mb-4" />
      )}
      {p.loading && <Spinner />}

      {!p.loading && tabs.length > 0 && (
        <>
          <Tabs
            tabs={tabs.map(({ id, label, count }) => ({ id, label, count }))}
            active={shown.id}
            onChange={setTab}
          />
          {shown.content}
        </>
      )}
    </ContentArea>
  );
}
