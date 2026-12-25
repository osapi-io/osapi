import { formatAgeSince, formatTime } from "@/lib/format";

interface TimeProps {
  /** An RFC 3339 time, as the API gives it. */
  value?: string;
  /** Show the time, with how long ago in the tooltip, as a log does. */
  absolute?: boolean;
}

/**
 * Time is how long ago a time was, such as "4m ago". Its tooltip has the
 * time and the time zone of the browser.
 */
export function Time({ value, absolute = false }: TimeProps) {
  if (!value) return <span className="text-text-muted">-</span>;
  if (Number.isNaN(new Date(value).getTime())) return <span>{value}</span>;
  const age = formatAgeSince(value);
  const ago = age ? `${age} ago` : "now";
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  return absolute ? (
    <time dateTime={value} title={`${ago}, ${zone}`}>
      {formatTime(value)}
    </time>
  ) : (
    <time dateTime={value} title={`${formatTime(value)} ${zone}`}>
      {ago}
    </time>
  );
}
