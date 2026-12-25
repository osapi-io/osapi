import { describe, expect, test } from "bun:test";
import { keyPath, reconcilerItem } from "@/lib/reconciler";

const id = "6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46";

describe("keyPath", () => {
  test.each<[string, string, string | undefined, string | undefined]>([
    ["a hostname after agents.", "agents.web-01", undefined, "/agents/web-01"],
    [
      "a machine ID after agents., by its key name",
      `agents.${id}`,
      "agents.web-02",
      "/agents/web-02",
    ],
    ["a machine ID, by its key name", id, "web-02", "/agents/web-02"],
    [
      "a machine ID at the end, by its key name",
      `accepted.${id}`,
      "accepted.web-02",
      "/agents/web-02",
    ],
    [
      "a hostname with dots in the key name",
      `accepted.${id}`,
      "accepted.web-02.example.ts.net",
      "/agents/web-02.example.ts.net",
    ],
    ["a machine ID with no key name", `accepted.${id}`, undefined, undefined],
    ["a key with no host", "tick", undefined, undefined],
    [
      "a host that is no agent",
      "controllers.controller-01",
      undefined,
      undefined,
    ],
  ])("%s", (_, key, key_name, want) => {
    expect(keyPath({ key, key_name })).toBe(want);
  });
});

describe("reconcilerItem", () => {
  test("a result is the reconciler on its host, the outcome and the key", () => {
    expect(
      reconcilerItem(
        {
          key: id,
          key_name: "web-02",
          host: "controller-01",
          outcome: "requeue",
          note: "pending removal",
          revision: 3,
          retries: 2,
          error: "the job timed out",
          time: "2026-12-20T10:05:00Z",
        },
        "cluster",
      ),
    ).toMatchObject({
      what: "Reconciled",
      who: "cluster on controller-01",
      status: "pending",
      label: "Requeued",
      link: { label: "web-02", to: "/agents/web-02", title: id, mono: false },
      note: "pending removal · revision 3 · 2 retries",
      error: "the job timed out",
    });
  });

  test("a key with no page is named with no link", () => {
    expect(
      reconcilerItem(
        {
          key: "tick",
          outcome: "done",
          retries: 0,
          time: "2026-12-20T10:00:00Z",
        },
        "agent-facts",
      ),
    ).toMatchObject({
      who: "agent-facts",
      what: "Reconciled",
      label: "Done",
      link: { label: "tick", to: undefined, mono: false },
      note: undefined,
    });
  });

  test("a machine ID that no agent has is an ID, in monospace", () => {
    expect(
      reconcilerItem(
        {
          key: "d530664edc1c431eb5ef1e9dfd6617a5",
          outcome: "done",
          retries: 0,
          time: "2026-12-20T10:00:00Z",
        },
        "cluster",
      ).link,
    ).toMatchObject({ mono: true, to: undefined });
  });
});
