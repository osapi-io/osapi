import type { AuditEntry } from "@/sdk/gen/schemas";
import { operationWords } from "@/lib/format";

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

/**
 * The operation of an entry in plain words: "Delete job by ID" for
 * DeleteJobByID, "agent · admit" for agent.admit, or the method and the
 * path of a request with no operation ID.
 */
export function auditOperation(e: AuditEntry): string {
  const id = e.operation_id || e.action;
  if (!id) return `${e.method} ${e.path}`;
  if (id.includes(".")) return operationWords(id);
  return id
    .split(/(?<=[a-z0-9])(?=[A-Z])|(?<=[A-Z])(?=[A-Z][a-z])/)
    .map((w, i) => (i === 0 || w === w.toUpperCase() ? w : w.toLowerCase()))
    .join(" ");
}

/**
 * Who made an entry: the actor of a change that did not go through the API,
 * or for a request, a person when the subject of its token is an email
 * address, else a token, as the started_by of a job says.
 */
export function actorKind(e: AuditEntry): string {
  return e.actor || (e.user.includes("@") ? "person" : "token");
}
