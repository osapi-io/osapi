import { afterEach, describe, expect, mock, test } from "bun:test";
import type { PlanStep } from "@/lib/plan";
import { runCardAction, runController } from "@/lib/run-controller";

const realFetch = globalThis.fetch;

afterEach(() => {
  globalThis.fetch = realFetch;
});

describe("runController", () => {
  test.each<[string, string, string]>([
    [
      "an upload escapes a /, ? and # in the name",
      "objectstore.upload",
      "/api/file/web%2Fa%3Fb%23c.conf?content_type=raw",
    ],
    [
      "a delete escapes a /, ? and # in the name",
      "objectstore.delete",
      "/api/file/web%2Fa%3Fb%23c.conf",
    ],
  ])("%s", async (_, run, url) => {
    const fetched = mock(
      async (_url: string, _init?: RequestInit) =>
        new Response("{}", { status: 200 }),
    );
    globalThis.fetch = fetched as unknown as typeof globalThis.fetch;
    const step: PlanStep = {
      id: "s1",
      run,
      target: "_any",
      with: { name: "web/a?b#c.conf", _file: new Blob(["x"]) },
    };
    await runController(step);
    expect(fetched.mock.calls[0]?.[0]).toBe(url);
  });
});

describe("runCardAction", () => {
  test.each<[string, string, string[]]>([
    [
      "a delete escapes a /, ? and # in the name",
      "objectstore.delete",
      ["/api/file/web%2Fa%3Fb%23c.conf"],
    ],
    ["another action sends nothing", "objectstore.list", []],
  ])("%s", async (_, action, urls) => {
    const fetched = mock(
      async (_url: string, _init?: RequestInit) =>
        new Response(null, { status: 204 }),
    );
    globalThis.fetch = fetched as unknown as typeof globalThis.fetch;
    await runCardAction(action, "web/a?b#c.conf");
    expect(fetched.mock.calls.map((c) => c[0])).toEqual(urls);
  });
});
