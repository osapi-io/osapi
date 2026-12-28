import type { ReactNode } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import { ArrowRight } from "lucide-react";
import { ContentArea } from "@/components/layout/content-area";
import { Chip } from "@/components/ui/chip";
import { DataTable } from "@/components/ui/data-table";
import { ErrorBanner } from "@/components/ui/error-banner";
import { PageHeader } from "@/components/ui/page-header";
import { Pagination } from "@/components/ui/pagination";
import { Spinner } from "@/components/ui/spinner";
import { StatusBadge } from "@/components/ui/status-badge";
import { Tabs } from "@/components/ui/tabs";
import { TextLink } from "@/components/ui/text-link";
import { enumLabel } from "@/lib/format";
import { patchParams } from "@/lib/search-params";

interface Column<T> {
  header: string;
  cell: (row: T) => ReactNode;
  align?: "left" | "right" | "center";
}

interface ListPageProps<T> {
  title: string;
  /** One line: what the list is. */
  description: string;
  /** Controls at the right of the title, such as a choice of view. */
  actions?: ReactNode;
  /**
   * The status chips, each with its count. A chip sets ?<param>= (status by
   * default), and the page reads the same parameter to filter or to fetch.
   */
  filter?: {
    param?: string;
    /** A chip with no count shows only its words. */
    options: { value: string; label?: string; count?: number }[];
    /** The count of All; without it, no All chip. */
    total?: number;
    /**
     * The words of the All chip, such as Changes when it filters too; with
     * them the chip shows also with no count.
     */
    allLabel?: string;
  };
  tabs?: {
    tabs: { id: string; label: string; count?: number }[];
    active: string;
    onChange: (id: string) => void;
  };
  loading?: boolean;
  error?: string | null;
  onRetry?: () => void;
  rows: T[];
  getRowKey: (row: T) => string;
  /** The status word of a row, the first column, which gives its tone. */
  status: (row: T) => string;
  /** Words in place of the status word, such as FIPS on. */
  statusLabel?: (row: T) => string;
  /** A tooltip of the status, such as the last error. */
  statusTitle?: (row: T) => string | undefined;
  /** The name of a row, the second column, a link to its page. */
  name: (row: T) => ReactNode;
  /** The header of the name, such as Host; Name by default. */
  nameHeader?: string;
  /**
   * The page of a row. Only a row with a page looks clickable, and it has →
   * at its end; a row with none does not open.
   */
  to?: (row: T) => string | undefined;
  /** The columns after Status and Name. */
  columns: Column<T>[];
  group?: (row: T) => string;
  empty?: string;
  /** One page of the rows: ?offset= in the URL, the page reads it too. */
  page?: { limit: number; total: number };
  /** In place of the table, such as cards. */
  body?: ReactNode;
  /** A compact card under the header, such as what the page is for. */
  notice?: ReactNode;
  /** More cards of the same look, after the table. */
  children?: ReactNode;
}

/**
 * ListPage is each list of the app: the title and one line, the status
 * chips with their counts in the URL, the tabs, then one table whose first
 * column is the status and whose second is the name. A row opens the page of
 * its thing: the whole row, Enter, or the name, and it has → at its end. A
 * row with no page has no hover, no pointer and no focus.
 */
export function ListPage<T>(p: ListPageProps<T>) {
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  const param = p.filter?.param ?? "status";
  const active = params.get(param) ?? "";
  // A new filter starts at the first page.
  const setFilter = (value: string) =>
    setParams((prev) => patchParams(prev, { [param]: value, offset: 0 }));

  return (
    <ContentArea>
      <PageHeader
        title={p.title}
        subtitle={p.description}
        actions={p.actions}
      />

      {p.notice}

      {p.tabs && <Tabs {...p.tabs} />}

      {p.filter && (
        <div className="mb-4 flex flex-wrap gap-2">
          {(p.filter.total !== undefined || p.filter.allLabel) && (
            <Chip
              count={p.filter.total}
              active={!active}
              onClick={() => setFilter("")}
            >
              {p.filter.allLabel ?? "All"}
            </Chip>
          )}
          {p.filter.options.map((o) => (
            <Chip
              key={o.value}
              count={o.count}
              active={active === o.value}
              onClick={() => setFilter(active === o.value ? "" : o.value)}
            >
              {o.label ?? enumLabel(o.value)}
            </Chip>
          ))}
        </div>
      )}

      {p.error && (
        <ErrorBanner message={p.error} className="mb-4" onRetry={p.onRetry} />
      )}
      {p.loading && <Spinner />}

      {!p.loading &&
        (p.body ?? (
          <DataTable
            rows={p.rows}
            getRowKey={p.getRowKey}
            group={p.group}
            empty={p.empty}
            onRowClick={
              p.to &&
              ((row) => {
                const to = p.to?.(row);
                if (to) void navigate(to);
              })
            }
            clickable={(row) => !!p.to?.(row)}
            columns={[
              {
                header: "Status",
                cell: (row) => (
                  <StatusBadge
                    status={p.status(row)}
                    label={p.statusLabel?.(row)}
                    title={p.statusTitle?.(row)}
                  />
                ),
              },
              {
                header: p.nameHeader ?? "Name",
                cell: (row) => {
                  const to = p.to?.(row);
                  return to ? (
                    // The row opens the page; the link is for a new tab.
                    <span onClick={(e) => e.stopPropagation()}>
                      <TextLink to={to} arrow={false} className="font-semibold">
                        {p.name(row)}
                      </TextLink>
                    </span>
                  ) : (
                    <span className="font-semibold">{p.name(row)}</span>
                  );
                },
              },
              ...p.columns,
              ...(p.to
                ? [
                    {
                      header: "",
                      align: "right" as const,
                      cell: (row: T) =>
                        p.to?.(row) && (
                          <ArrowRight
                            aria-hidden
                            className="ml-auto h-4 w-4 text-text-muted"
                          />
                        ),
                    },
                  ]
                : []),
            ]}
          />
        ))}

      {p.page && (
        <div className="mt-4">
          <Pagination
            offset={Number(params.get("offset")) || 0}
            limit={p.page.limit}
            total={p.page.total}
            onChange={(o) =>
              setParams((prev) => patchParams(prev, { offset: o }))
            }
          />
        </div>
      )}

      {p.children}
    </ContentArea>
  );
}
