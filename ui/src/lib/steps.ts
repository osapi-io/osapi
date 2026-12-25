import type { JobDetailResponse, Step } from "@/sdk/gen/schemas";

/** One step of a tree, with how deep it is: 0 for a call that the job made. */
export interface StepRow {
  depth: number;
  step: Step;
  /** Its place in the tree, such as 0.1: a stable key for a row. */
  path: string;
}

/**
 * The steps of a host as rows of a tree, each after the step that called
 * it, as osapi client job get prints them: dns update, then netconfig update
 * under it, then managedfile update under that.
 */
export function stepRows(
  steps: readonly Step[],
  depth = 0,
  parent = "",
): StepRow[] {
  return steps.flatMap((step, i) => {
    const path = parent ? `${parent}.${i}` : `${i}`;
    return [
      { depth, step, path },
      ...stepRows(step.steps ?? [], depth + 1, path),
    ];
  });
}

/** The steps of one host. */
export interface HostSteps {
  hostname: string;
  steps: Step[];
}

/** The responses of a job that have steps, each with its host. */
export function hostSteps(job: JobDetailResponse): HostSteps[] {
  return (job.responses ?? [])
    .filter((r) => (r.steps ?? []).length > 0)
    .map((r) => ({ hostname: r.hostname, steps: r.steps ?? [] }));
}

/**
 * The label of a step: behavior.method for a call of a method, or root: and
 * the step or the program with its target for work that the root broker ran,
 * as osapi client job get prints it: root: write path=/etc/netplan/x.yaml.
 */
export function stepLabel(step: Step): string {
  const label = step.root
    ? `root: ${step.method}`
    : `${step.behavior}.${step.method}`;
  return `${label} ${step.target ?? ""}`.trim();
}

/**
 * jobHosts are the hosts of a job: each host that answered or that has a
 * state, by name. A job sent to _all or a label has a row for each host, so
 * the job page never shows one of them as the host of the job. A job with no
 * answer yet has the host that took it, when it has one.
 */
export function jobHosts(job: JobDetailResponse): string[] {
  const hosts = new Set<string>();
  for (const r of job.responses ?? []) hosts.add(r.hostname);
  for (const st of job.agent_states ?? []) hosts.add(st.hostname);
  if (hosts.size === 0 && job.hostname) hosts.add(job.hostname);
  return [...hosts].sort();
}

/**
 * jobDone is the hosts of a job that are done of the hosts that it expects,
 * such as 2/3, as the job API counts them; the API leaves out a count of 0.
 */
export function jobDone(job: JobDetailResponse): string | undefined {
  return job.hosts_expected === undefined
    ? undefined
    : `${job.hosts_done ?? 0}/${job.hosts_expected}`;
}
