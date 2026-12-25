/**
 * The result of an entry as a status word, from its HTTP status: ok,
 * refused for 401 and 403, rejected for another 4xx, failed for a 5xx.
 */
export function auditResult(code: number): string {
  if (code === 401 || code === 403) return "refused";
  if (code >= 500) return "failed";
  if (code >= 400) return "rejected";
  return "ok";
}
