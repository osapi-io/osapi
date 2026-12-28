/** The process of a reconciler, as the UI names it. */
export function processLabel(p: string): string {
  return p === "nats" ? "NATS" : p.charAt(0).toUpperCase() + p.slice(1);
}

const processRoot: Record<string, string> = {
  controller: "/controller",
  nats: "/nats",
  agent: "/agents",
};

/**
 * The page of a process: /controller/<host>, /nats/<host> or
 * /agents/<host>; a kind with no page has none.
 */
export function processPage(
  component: string,
  hostname: string,
): string | undefined {
  const root = processRoot[component];
  return root && `${root}/${encodeURIComponent(hostname)}`;
}
