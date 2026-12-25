import { describe, expect, test } from "bun:test";
import { patchParams } from "@/lib/search-params";

describe("patchParams", () => {
  test.each<
    [string, string, Record<string, string | number | boolean>, string]
  >([
    ["a filter is set", "", { status: "failed" }, "status=failed"],
    [
      "a new filter goes back to the first page",
      "status=failed&offset=40",
      { status: "completed", offset: 0 },
      "status=completed",
    ],
    ["an empty filter is not in the URL", "user=ops", { user: "" }, ""],
    ["false is not in the URL", "reads=true", { reads: false }, ""],
    ["true is in the URL", "", { reads: true }, "reads=true"],
    [
      "the other keys stay",
      "view=deadletters",
      { offset: 20 },
      "view=deadletters&offset=20",
    ],
  ])("%s", (_, from, patch, want) => {
    expect(patchParams(new URLSearchParams(from), patch).toString()).toBe(want);
  });
});
