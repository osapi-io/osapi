import { cn } from "@/lib/cn";
import { Card, CardContent } from "@/components/ui/card";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";

interface StatCardProps {
  label: string;
  value: ReactNode;
  detail?: ReactNode;
  truncateDetail?: boolean;
  className?: string;
  // to makes the card a link to the page that shows what it counts, such as
  // the Jobs page filtered on failed. The link covers the card, under its
  // text, so a link in the detail with "relative z-10" is a link of its own:
  // a link cannot hold a link.
  to?: string;
}

export function StatCard({
  label,
  value,
  detail,
  truncateDetail,
  className,
  to,
}: StatCardProps) {
  return (
    <Card
      className={cn(
        "relative p-3",
        to && "transition-colors hover:border-primary",
        className,
      )}
    >
      {to && (
        <Link
          to={to}
          aria-label={label}
          className="absolute inset-0 rounded-lg focus-visible:outline-2"
        />
      )}
      <CardContent className="p-0">
        <p className="text-xs font-medium text-text-muted">{label}</p>
        <p className="text-lg font-semibold text-text">{value}</p>
        {detail != null && (
          <p
            className={cn(
              "text-xs text-text-muted",
              truncateDetail && "truncate",
            )}
          >
            {detail}
          </p>
        )}
      </CardContent>
    </Card>
  );
}
