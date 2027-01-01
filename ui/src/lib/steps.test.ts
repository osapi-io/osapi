import { describe, expect, test } from "bun:test";
import type { JobDetailResponse } from "@/sdk/gen/schemas";
import { hostSteps, jobHosts, stepLabel, stepRows } from "@/lib/steps";

// A dns update on two hosts: web-01 changed netconfig and its file, and
// web-02 failed in managedfile. db-01 answered with no steps.
const job: JobDetailResponse = {
  id: "j-1",
  status: "partial_failure",
  changed: true,
  chain: [
    "web-01: netconfig update (changed) → managedfile update (changed)",
    "web-02: netconfig update → managedfile update (failed)",
  ],
  responses: [
    { hostname: "db-01", status: "completed", changed: false },
    {
      hostname: "web-01",
      status: "completed",
      changed: true,
      steps: [
        {
          behavior: "netconfig",
          method: "update",
          changed: true,
          duration_ms: 40,
          steps: [
            {
              behavior: "managedfile",
              method: "update",
              changed: true,
              duration_ms: 12,
            },
          ],
        },
      ],
    },
    {
      hostname: "web-02",
      status: "failed",
      changed: null,
      steps: [
        {
          behavior: "netconfig",
          method: "update",
          changed: null,
          duration_ms: 30,
          steps: [
            {
              behavior: "managedfile",
              method: "update",
              error: "permission denied",
              changed: null,
              duration_ms: 5,
            },
          ],
        },
      ],
    },
  ],
};

describe("hostSteps", () => {
  test("has each host that answered with steps, in order", () => {
    expect(hostSteps(job).map((h) => h.hostname)).toEqual(["web-01", "web-02"]);
  });

  test("is empty for a job with no responses", () => {
    expect(hostSteps({ id: "j-2", changed: null })).toEqual([]);
  });
});

describe("stepRows", () => {
  test("puts each step under the step that called it", () => {
    const rows = stepRows(hostSteps(job)[0].steps);
    expect(
      rows.map((r) => [r.depth, `${r.step.behavior}.${r.step.method}`]),
    ).toEqual([
      [0, "netconfig.update"],
      [1, "managedfile.update"],
    ]);
  });

  test("keeps the error of a nested step that failed", () => {
    const rows = stepRows(hostSteps(job)[1].steps);
    expect(rows[1].step.error).toBe("permission denied");
    expect(rows[1].depth).toBe(1);
  });

  test("goes as deep as the calls go", () => {
    const rows = stepRows([
      {
        behavior: "a",
        method: "m",
        changed: null,
        duration_ms: 1,
        steps: [
          {
            behavior: "b",
            method: "m",
            changed: null,
            duration_ms: 1,
            steps: [
              { behavior: "c", method: "m", changed: null, duration_ms: 1 },
            ],
          },
          { behavior: "d", method: "m", changed: null, duration_ms: 1 },
        ],
      },
    ]);
    expect(rows.map((r) => [r.depth, r.step.behavior])).toEqual([
      [0, "a"],
      [1, "b"],
      [2, "c"],
      [1, "d"],
    ]);
  });

  test("labels a method as behavior.method and root work as root:", () => {
    const cases: [Parameters<typeof stepLabel>[0], string][] = [
      [
        { behavior: "dns", method: "update", changed: null, duration_ms: 1 },
        "dns.update",
      ],
      [
        {
          behavior: "managedfile",
          method: "write",
          root: true,
          requester: "dns",
          target: "path=/etc/netplan/60-osapi.yaml",
          changed: null,
          duration_ms: 1,
        },
        "root: write path=/etc/netplan/60-osapi.yaml",
      ],
      [
        {
          behavior: "netconfig",
          method: "netplan",
          root: true,
          changed: null,
          duration_ms: 1,
        },
        "root: netplan",
      ],
      [
        {
          behavior: "agent",
          method: "config.set",
          target: "version 7",
          changed: null,
          duration_ms: 1,
        },
        "agent.config.set version 7",
      ],
    ];
    for (const [step, want] of cases) {
      expect(stepLabel(step)).toBe(want);
    }
  });
});

describe("jobHosts", () => {
  test("a job sent to _all has each host that answered, not one", () => {
    expect(
      jobHosts({
        target: "_all",
        hostname: "web-02",
        responses: [{ hostname: "web-02" }, { hostname: "db-01" }],
        agent_states: [{ hostname: "web-01" }, { hostname: "web-02" }],
      } as JobDetailResponse),
    ).toEqual(["db-01", "web-01", "web-02"]);
  });

  test("a job with no answer yet has the host that took it", () => {
    expect(jobHosts({ hostname: "web-01", changed: null })).toEqual(["web-01"]);
  });

  test("a job that no host took has no hosts", () => {
    expect(jobHosts({ changed: null })).toEqual([]);
  });
});
