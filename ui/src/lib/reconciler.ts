/** The process of a reconciler, as the UI names it. */
export function processLabel(p: string): string {
  return p === "nats" ? "NATS" : p.charAt(0).toUpperCase() + p.slice(1);
}
