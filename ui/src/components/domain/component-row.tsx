import { Link } from "react-router-dom";
import { cn } from "@/lib/cn";
import { HealthDot } from "@/components/ui/health-dot";
import { Text } from "@/components/ui/text";
import { useStatus } from "@/hooks/use-status";

interface ComponentRowProps {
  name: string;
  status: string;
  address?: string;
  // Where a person opens the component, from its url config key. An http or
  // https url is a link; another scheme, such as nats://, is text. Both have
  // the link color, so each url on a card looks the same.
  url?: string;
  // Why the status is not ok, such as the loop of the controller that failed.
  // It has the color of the status.
  error?: string;
  // The page that shows more, which the name links to.
  to?: string;
  isLast?: boolean;
}

function isWebURL(url: string) {
  return /^https?:\/\//i.test(url);
}

export function ComponentRow({
  name,
  status,
  address,
  url,
  error,
  to,
  isLast,
}: ComponentRowProps) {
  const statusColor = useStatus();
  // The url sits on its own line under the address, as in the CLI, so a
  // long one is never cut and every row keeps the same shape.
  return (
    <div
      className={cn(
        "px-3 py-1.5 text-xs",
        !isLast && "border-b border-border/20",
      )}
    >
      <div className="flex items-center gap-2">
        <HealthDot status={statusColor.dot(status)} />
        <Text className="font-medium">
          {to ? (
            <Link to={to} className="hover:underline">
              {name}
            </Link>
          ) : (
            name
          )}
        </Text>
        {address && <Text variant="muted">{address}</Text>}
        {/* The dot says ok. The word shows only when it is not ok, so a
            card of healthy rows has one mark per row, not two. */}
        {statusColor.dot(status) !== "ok" && (
          <Text variant={statusColor.text(status)} className="ml-auto">
            {status}
          </Text>
        )}
      </div>
      {error && (
        <Text
          variant={statusColor.text(status)}
          truncate
          as="p"
          className="mt-0.5 pl-4"
          title={error}
        >
          {error}
        </Text>
      )}
      {url && (
        <div className="mt-0.5 flex min-w-0 items-center gap-1 pl-4">
          <Text variant="muted">↳</Text>
          {isWebURL(url) ? (
            <a
              href={url}
              target="_blank"
              rel="noopener noreferrer"
              className="truncate text-heading-1 underline-offset-[0.2em] hover:underline"
              title={url}
            >
              {url}
            </a>
          ) : (
            <Text className="truncate text-heading-1" title={url}>
              {url}
            </Text>
          )}
        </div>
      )}
    </div>
  );
}
