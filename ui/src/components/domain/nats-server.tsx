import { formatTime } from "@/lib/format";
import type { NATSConnection } from "@/sdk/gen/schemas";

/**
 * NATSServer is the NATS server that a process is on: its name and its
 * address, as the NATS and ADDRESS columns of osapi client health status
 * print them, or its URL when the process has neither. Its title has the
 * rest: the configured URLs, the ID, the other servers that it announced
 * and the time of the last reconnect.
 */
export function NATSServer({ connection: c }: { connection: NATSConnection }) {
  const title = [
    c.configured?.length && `Configured: ${c.configured.join(", ")}`,
    c.server_id && `Server ID: ${c.server_id}`,
    c.known?.length && `Known: ${c.known.join(", ")}`,
    c.reconnected_at && `Reconnected: ${formatTime(c.reconnected_at)}`,
  ]
    .filter(Boolean)
    .join("\n");
  const name = [c.server_name, c.addr].filter(Boolean).join(" · ");
  return <span title={title || undefined}>{name || c.url}</span>;
}
