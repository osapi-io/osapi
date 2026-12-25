import { describe, expect, test } from "bun:test";
import { keyPath, reconcilerItem } from "@/lib/reconciler";

const id = "6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46";
const names = new Map([[id, "web-02"]]);

describe("keyPath", () => {
  test.each<[string, string | undefined]>([
    ["agents.web-01", "/agents/web-01"],
    [`agents.${id}`, "/agents/web-02"],
    [id, "/agents/web-02"],
    [`accepted.${id}`, "/agents/web-02"],
    ["tick", undefined],
    ["controllers.controller-01", undefined],
  ])("%s", (key, want) => {
    expect(keyPath(key, names)).toBe(want);
  });
});

describe("reconcilerItem", () => {
  test("a result is the reconciler on its host, the outcome and the key", () => {
    expect(
      reconcilerItem(
        {
          key: id,
          host: "controller-01",
          outcome: "requeue",
          note: "pending removal",
          revision: 3,
          retries: 2,
          error: "the job timed out",
          time: "2026-12-20T10:05:00Z",
        },
        "cluster",
        names,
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
        names,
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
        names,
      ).link,
    ).toMatchObject({ mono: true, to: undefined });
  });
});
