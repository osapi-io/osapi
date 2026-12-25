import { cn } from "@/lib/cn";
import { HealthDot } from "@/components/ui/health-dot";
import { Text } from "@/components/ui/text";
import { TextLink } from "@/components/ui/text-link";
import { useStatus } from "@/hooks/use-status";

interface ComponentRowProps {
  name: string;
  status: string;
  /** The address that the part binds, a detail for a developer. */
  address?: string;
  /**
   * Where a person opens the part, from its url config key: an http or https
   * address opens in a new tab; another scheme, such as grpcs://, is text
   * with a copy button.
   */
  url?: string;
  /** Why the status is not ok, in the color of the status. */
  error?: string;
  /** The page of the app that shows more, which the name links to. */
  to?: string;
  isLast?: boolean;
}

/**
 * ComponentRow is one part of a process: a status dot and its word, the
 * name, which links to its page when it has one, its error, and the
 * address that a person opens it at.
 */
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
  return (
    <div
      className={cn(
        "px-3 py-1.5 text-body",
        !isLast && "border-b border-border/20",
      )}
    >
      <div className="flex min-w-0 items-center gap-2">
        <HealthDot status={statusColor.dot(status)} />
        <span className="whitespace-nowrap font-medium">
          {to ? <TextLink to={to}>{name}</TextLink> : name}
        </span>
        {address && (
          <span className="min-w-0 font-mono text-code text-text-muted wrap-anywhere">
            {address}
          </span>
        )}
        <Text
          variant={statusColor.text(status)}
          className="ml-auto whitespace-nowrap"
        >
          {status}
        </Text>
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
        <div className="mt-0.5 flex min-w-0 pl-4">
          <TextLink href={url} />
        </div>
      )}
    </div>
  );
}
