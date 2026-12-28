import { cn } from "@/lib/cn";
import { Card, CardContent } from "@/components/ui/card";
import { ChevronRight } from "lucide-react";
import { Fragment, type KeyboardEvent, type ReactNode } from "react";

interface ColumnDef<T> {
  header: string;
  align?: "left" | "right" | "center";
  cell: (row: T) => ReactNode;
  className?: string;
}

interface DataTableProps<T> {
  columns: ColumnDef<T>[];
  rows: T[];
  getRowKey: (row: T, index: number) => string | number;
  compact?: boolean;
  /** What an empty table says, in one row; the CLI says "None.". */
  empty?: string;
  /**
   * Called when a row is clicked, or has focus and gets Enter or Space, such
   * as to expand it or to open its page.
   */
  onRowClick?: (row: T) => void;
  /**
   * The rows that onRowClick takes; each row by default. Only such a row has
   * the hover, the pointer, the focus and the keys: a row that does nothing
   * does not look clickable.
   */
  clickable?: (row: T) => boolean;
  /**
   * What shows in a full-width row under a row, when it is not undefined.
   * With onRowClick, each row is expandable: a chevron at its start turns
   * down when it is open.
   */
  expanded?: (row: T) => ReactNode | undefined;
  /** The group of a row: a row of its own heads each group, in order. */
  group?: (row: T) => string;
  className?: string;
}

const alignClass = {
  left: "text-left",
  right: "text-right",
  center: "text-center",
};

export function DataTable<T>({
  columns,
  rows,
  getRowKey,
  compact = true,
  empty = "None.",
  onRowClick,
  clickable,
  expanded,
  group,
  className,
}: DataTableProps<T>) {
  const hPad = compact ? "px-3" : "px-4";
  const hVPad = compact ? "py-2" : "py-2.5";
  const cVPad = compact ? "py-1.5" : "py-2";
  const expandable = onRowClick !== undefined && expanded !== undefined;
  const span = columns.length + (expandable ? 1 : 0);

  // A key in a control of the row, such as a button, is the control's.
  const onRowKey = (e: KeyboardEvent, row: T) => {
    if (e.target !== e.currentTarget) return;
    if (e.key !== "Enter" && e.key !== " ") return;
    e.preventDefault();
    onRowClick?.(row);
  };

  return (
    <Card className={className}>
      <CardContent className="overflow-x-auto p-0">
        <table className="w-full text-body">
          <thead>
            <tr className="border-b border-border/40 text-left text-text-muted">
              {expandable && (
                <th className="w-8">
                  <span className="sr-only">Open</span>
                </th>
              )}
              {columns.map((col) => (
                <th
                  key={col.header}
                  className={cn(
                    hPad,
                    hVPad,
                    "text-small font-medium uppercase tracking-wide",
                    alignClass[col.align ?? "left"],
                    col.className,
                  )}
                >
                  {col.header}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.length === 0 && (
              <tr>
                <td
                  colSpan={span}
                  className={cn(hPad, cVPad, "text-text-muted")}
                >
                  {empty}
                </td>
              </tr>
            )}
            {rows.map((row, rowIdx) => {
              const heading = group?.(row);
              const startsGroup =
                heading !== undefined &&
                (rowIdx === 0 || group?.(rows[rowIdx - 1]) !== heading);
              const detail = expanded?.(row);
              const open = detail !== undefined;
              const click =
                onRowClick && (clickable?.(row) ?? true)
                  ? onRowClick
                  : undefined;

              return (
                <Fragment key={getRowKey(row, rowIdx)}>
                  {startsGroup && (
                    <tr>
                      <td
                        colSpan={span}
                        className={cn(
                          hPad,
                          cVPad,
                          "border-t border-border/30 font-semibold text-text-muted",
                        )}
                      >
                        {heading}
                      </td>
                    </tr>
                  )}
                  <tr
                    // One height for each row, also a row with buttons.
                    className={cn(
                      "h-10 border-b border-border/20 last:border-0",
                      click &&
                        "cursor-pointer transition-colors hover:bg-white/[0.06] focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-accent-light",
                      open && "bg-white/[0.03]",
                    )}
                    tabIndex={click ? 0 : undefined}
                    aria-expanded={expandable ? open : undefined}
                    onClick={click && (() => click(row))}
                    onKeyDown={click && ((e) => onRowKey(e, row))}
                  >
                    {expandable && (
                      <td className="w-8 pl-3">
                        <ChevronRight
                          aria-hidden
                          className={cn(
                            "h-4 w-4 text-text-muted transition-transform",
                            open && "rotate-90",
                          )}
                        />
                      </td>
                    )}
                    {columns.map((col, colIdx) => (
                      <td
                        key={colIdx}
                        className={cn(
                          hPad,
                          cVPad,
                          alignClass[col.align ?? "left"],
                          col.className,
                        )}
                      >
                        {col.cell(row)}
                      </td>
                    ))}
                  </tr>
                  {open && (
                    <tr className="border-b border-border/20">
                      <td colSpan={span} className="px-6 py-3">
                        {detail}
                      </td>
                    </tr>
                  )}
                </Fragment>
              );
            })}
          </tbody>
        </table>
      </CardContent>
    </Card>
  );
}
