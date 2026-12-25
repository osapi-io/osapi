import { cn } from "@/lib/cn";
import { Card, CardContent } from "@/components/ui/card";
import { ArrowUpRight } from "lucide-react";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";

interface StatCardProps {
  label: string;
  value: ReactNode;
  /** Text under the value. It holds no link: the tile is the link. */
  detail?: ReactNode;
  truncateDetail?: boolean;
  className?: string;
  /**
   * The page that shows what the tile counts, such as the Jobs page filtered
   * on failed. Then the whole tile is one link, with an arrow at its top
   * right.
   */
  to?: string;
  /** A count that needs a person: the value and the border take the color. */
  tone?: "warn" | "error";
}

const toneText = { warn: "text-status-pending", error: "text-status-error" };

export function StatCard({
  label,
  value,
  detail,
  truncateDetail,
  className,
  to,
  tone,
}: StatCardProps) {
  const content = (
    <CardContent className="p-0">
      <div className="flex items-center gap-2">
        <p className="text-small font-medium text-text-muted">{label}</p>
        {to && (
          <ArrowUpRight
            aria-hidden
            className="ml-auto h-3.5 w-3.5 text-text-muted transition-colors group-hover:text-text"
          />
        )}
      </div>
      <p className={cn("text-section", tone ? toneText[tone] : "text-text")}>
        {value}
      </p>
      {detail != null && (
        <p
          className={cn(
            "text-small text-text-muted",
            truncateDetail && "truncate",
          )}
        >
          {detail}
        </p>
      )}
    </CardContent>
  );

  if (!to) {
    return (
      <Card variant={tone} className={cn("p-3", className)}>
        {content}
      </Card>
    );
  }

  return (
    <Link
      to={to}
      className={cn(
        "group block rounded-lg focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent-light",
        className,
      )}
    >
      <Card
        variant={tone}
        className="h-full p-3 group-hover:border-white/30 group-hover:bg-white/[0.04]"
      >
        {content}
      </Card>
    </Link>
  );
}
