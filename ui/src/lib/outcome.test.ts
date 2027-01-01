import { describe, expect, test } from "bun:test";
import {
  followPending,
  hasPending,
  hostOutcome,
  hostOutcomes,
  settle,
  withPending,
} from "@/lib/outcome";
import { RowStatus } from "@/sdk/gen/schemas";

describe("hostOutcome", () => {
  test("a host that did not answer is a timeout, not a failure", () => {
    expect(
      hostOutcome({
        status: RowStatus.timeout,
        error: "timeout: agent did not respond",
      }),
    ).toBe(RowStatus.timeout);
  });

  test("a skipped host is skipped, though it carries an error", () => {
    expect(
      hostOutcome({ status: RowStatus.skipped, error: "unsupported" }),
    ).toBe(RowStatus.skipped);
  });

  test("a pending change is pending, not failed, though it carries text", () => {
    expect(
      hostOutcome({
        status: RowStatus.pending,
        error: "pending: the rescue rolls the change back at 10:00",
      }),
    ).toBe(RowStatus.pending);
  });

  test("a read that found no item is not_found, though it carries text", () => {
    expect(
      hostOutcome({ status: RowStatus.not_found, error: "no such unit" }),
    ).toBe(RowStatus.not_found);
  });

  test("a host with an error is failed", () => {
    expect(hostOutcome({ status: RowStatus.failed, error: "boom" })).toBe(
      RowStatus.failed,
    );
  });
});

describe("hostOutcomes", () => {
  test("a host counts once, as its worst entry", () => {
    expect(
      hostOutcomes([
        { hostname: "a", status: RowStatus.ok },
        { hostname: "a", status: RowStatus.timeout },
        { hostname: "b", status: RowStatus.ok, changed: true },
      ]),
    ).toEqual([RowStatus.timeout, "changed"]);
  });

  test("not_found is worse than skipped and better than a timeout", () => {
    expect(
      hostOutcomes([
        { hostname: "a", status: RowStatus.skipped },
        { hostname: "a", status: RowStatus.not_found },
        { hostname: "b", status: RowStatus.not_found },
        { hostname: "b", status: RowStatus.timeout },
      ]),
    ).toEqual([RowStatus.not_found, RowStatus.timeout]);
  });
});

describe("withPending", () => {
  test("pending comes after changed, in the order of the catalog", () => {
    expect(
      withPending(["ok", "changed", "skipped", "timeout", "failed"]),
    ).toEqual(["ok", "changed", "pending", "skipped", "timeout", "failed"]);
  });

  test("an order that has pending stays as it is", () => {
    expect(withPending(["ok", "pending", "failed"])).toEqual([
      "ok",
      "pending",
      "failed",
    ]);
  });
});

describe("hasPending", () => {
  test("a result with a pending host has one", () => {
    expect(
      hasPending({
        results: [
          { hostname: "web-01", status: "ok" },
          { hostname: "web-02", status: "pending" },
        ],
      }),
    ).toBe(true);
  });

  test("a result with no pending host, or with no hosts, has none", () => {
    expect(
      hasPending({ results: [{ hostname: "web-01", status: "ok" }] }),
    ).toBe(false);
    expect(hasPending({ name: "a.conf" })).toBe(false);
    expect(hasPending(undefined)).toBe(false);
  });
});

describe("settle", () => {
  const pending = {
    job_id: "j-1",
    results: [
      {
        hostname: "web-01",
        status: "pending",
        error: "pending: the rescue rolls the change back at 10:00",
        changed: true,
      },
      { hostname: "web-02", status: "pending", error: "pending: 10:00" },
      { hostname: "web-03", status: "pending", error: "pending: 10:00" },
      { hostname: "web-04", status: "ok", changed: false },
    ],
  };

  test("each host takes the final state of its job", () => {
    const got = settle(pending, {
      changed: true,
      responses: [
        {
          hostname: "web-01",
          status: "completed",
          changed: true,
          data: { changed: true, name: "eth0" },
        },
        {
          hostname: "web-02",
          status: "failed",
          changed: null,
          error: "rolled back: the agent lost the controller",
        },
        { hostname: "web-03", status: "pending", changed: null },
      ],
    }) as { job_id: string; results: Record<string, unknown>[] };
    expect(got.job_id).toBe("j-1");
    expect(got.results[0]).toEqual({
      hostname: "web-01",
      status: "ok",
      error: undefined,
      changed: true,
      name: "eth0",
    });
    expect(got.results[1]).toEqual({
      hostname: "web-02",
      status: "failed",
      error: "rolled back: the agent lost the controller",
    });
    expect(got.results[2]).toEqual(pending.results[2]);
    expect(got.results[3]).toEqual(pending.results[3]);
    expect(hostOutcomes(got.results)).toEqual([
      "changed",
      RowStatus.failed,
      RowStatus.pending,
      RowStatus.ok,
    ]);
  });

  test("a job with no answer for the host keeps the host pending", () => {
    const got = settle(pending, { changed: null }) as { results: unknown[] };
    expect(got.results).toEqual(pending.results);
  });

  test("a result with no hosts is as it was", () => {
    const data = { name: "a.conf" };
    expect(settle(data, { changed: null, responses: [] })).toBe(data);
  });
});

describe("followPending", () => {
  const first = {
    job_id: "j-1",
    results: [{ hostname: "web-01", status: "pending", error: "pending" }],
  };
  const wait = async () => {};

  test("it reads the job until the host settles, and gives each new state", async () => {
    const answers = [
      undefined,
      {
        changed: null,
        responses: [
          { hostname: "web-01", status: "pending" as const, changed: null },
        ],
      },
      {
        changed: true,
        responses: [
          { hostname: "web-01", status: "completed" as const, changed: true },
        ],
      },
    ];
    const reads: string[] = [];
    const updates: [unknown, unknown][] = [];
    await followPending(
      first,
      async (id) => {
        reads.push(id);
        return answers[reads.length - 1];
      },
      (from, to) => updates.push([from, to]),
      wait,
      10,
    );
    expect(reads).toEqual(["j-1", "j-1", "j-1"]);
    expect(updates).toHaveLength(1);
    expect(updates[0][0]).toBe(first);
    expect(hasPending(updates[0][1])).toBe(false);
  });

  test("a read that fails is tried again, up to tries", async () => {
    let reads = 0;
    await followPending(
      first,
      async () => {
        reads++;
        throw new Error("down");
      },
      () => {},
      wait,
      3,
    );
    expect(reads).toBe(3);
  });

  test("a result with no job or no pending host is not read", async () => {
    let reads = 0;
    const fetchJob = async () => {
      reads++;
      return { changed: null };
    };
    await followPending(
      { results: first.results },
      fetchJob,
      () => {},
      wait,
      3,
    );
    await followPending(
      { job_id: "j-1", results: [{ hostname: "web-01", status: "ok" }] },
      fetchJob,
      () => {},
      wait,
      3,
    );
    expect(reads).toBe(0);
  });
});
