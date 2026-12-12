import {
  AgentJobStatus,
  RowStatus,
  type JobDetailResponse,
} from "@/sdk/gen/schemas";

/**
 * What one host's result counts as in a summary line: its status, or
 * changed for a host whose write changed it.
 */
export type HostOutcome = RowStatus | "changed";

/**
 * hostOutcome is the outcome of one host's result. A skipped, not_found,
 * timed-out or pending host carries an error, so its status is read first:
 * none is a failure. not_found is a read that found no item, an answer. A
 * pending change waits for the controller's confirm.
 */
export function hostOutcome(r: {
  status?: RowStatus;
  error?: string;
  changed?: boolean;
  exit_code?: number;
}): HostOutcome {
  if (r.status === RowStatus.skipped) return RowStatus.skipped;
  if (r.status === RowStatus.not_found) return RowStatus.not_found;
  if (r.status === RowStatus.timeout) return RowStatus.timeout;
  if (r.status === RowStatus.pending) return RowStatus.pending;
  if (r.status === RowStatus.failed || r.error) return RowStatus.failed;
  if (r.exit_code !== undefined && r.exit_code !== 0) return RowStatus.failed;
  return r.changed ? "changed" : RowStatus.ok;
}

const worst: HostOutcome[] = [
  RowStatus.failed,
  RowStatus.timeout,
  RowStatus.pending,
  RowStatus.not_found,
  RowStatus.skipped,
  "changed",
  RowStatus.ok,
];

/**
 * hostOutcomes is one outcome for each host of a result's entries, the
 * worst of the host's entries, as the CLI's summary counts hosts: a result
 * with several entries for one host, such as a schedule list, counts it once.
 */
export function hostOutcomes(
  results: {
    hostname?: string;
    status?: RowStatus;
    error?: string;
    changed?: boolean;
    exit_code?: number;
  }[],
): HostOutcome[] {
  const byHost = new Map<string, HostOutcome>();
  results.forEach((r, i) => {
    const host = r.hostname ?? `#${i}`;
    const o = hostOutcome(r);
    const cur = byHost.get(host);
    if (!cur || worst.indexOf(o) < worst.indexOf(cur)) byHost.set(host, o);
  });
  return [...byHost.values()];
}

/**
 * withPending is the order of the outcomes of the catalog, from the best to
 * the worst, with pending after changed: the CLI's summary has no pending,
 * because the CLI waits for the confirm. The UI shows a pending host until
 * its job settles.
 */
export function withPending(order: readonly string[]): string[] {
  if (order.includes(RowStatus.pending)) return [...order];
  const i = order.indexOf("changed");
  return [...order.slice(0, i + 1), RowStatus.pending, ...order.slice(i + 1)];
}

/** hasPending reports whether a result has a host whose change is pending. */
export function hasPending(data: unknown): boolean {
  const r = (data as { results?: unknown })?.results;
  return (
    Array.isArray(r) &&
    r.some((x) => (x as { status?: unknown })?.status === RowStatus.pending)
  );
}

/**
 * settle is the result with each pending host as its job ends: ok, with
 * the result that the agent wrote after the confirm, or failed, with the
 * error of the rollback. A host whose job is still pending stays pending.
 * The first answer of a pending change is not its final state.
 */
export function settle(data: unknown, job: JobDetailResponse): unknown {
  const d = data as { results?: unknown };
  if (!Array.isArray(d?.results)) return data;
  const byHost = new Map((job.responses ?? []).map((r) => [r.hostname, r]));
  return {
    ...d,
    results: (d.results as Record<string, unknown>[]).map((row) => {
      if (row.status !== RowStatus.pending) return row;
      const resp = byHost.get(String(row.hostname));
      switch (resp?.status) {
        case AgentJobStatus.completed: {
          const fields =
            resp.data && typeof resp.data === "object" ? resp.data : {};
          return {
            ...row,
            ...fields,
            hostname: row.hostname,
            status: RowStatus.ok,
            error: undefined,
            changed: resp.changed ?? row.changed,
          };
        }
        case AgentJobStatus.failed:
          return {
            ...row,
            status: RowStatus.failed,
            error: resp.error ?? row.error,
          };
        default:
          return row;
      }
    }),
  };
}

/**
 * followPending reads the job of a result with a pending host again, after
 * each wait, until no host is pending, or until it has read tries times. It
 * gives each new state of the result to onUpdate. A read that fails is
 * tried again after the next wait.
 */
export async function followPending(
  data: unknown,
  fetchJob: (id: string) => Promise<JobDetailResponse | undefined>,
  onUpdate: (from: unknown, to: unknown) => void,
  wait: () => Promise<void>,
  tries: number,
): Promise<void> {
  const jobId = (data as { job_id?: unknown })?.job_id;
  if (typeof jobId !== "string") return;
  let cur = data;
  for (let i = 0; i < tries && hasPending(cur); i++) {
    await wait();
    let job: JobDetailResponse | undefined;
    try {
      job = await fetchJob(jobId);
    } catch {
      continue;
    }
    if (!job) continue;
    const next = settle(cur, job);
    if (JSON.stringify(next) === JSON.stringify(cur)) continue;
    onUpdate(cur, next);
    cur = next;
  }
}
