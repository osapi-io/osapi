import { describe, expect, test } from "bun:test";
import { cn } from "@/lib/cn";

describe("cn", () => {
  test.each<[string, string[], string]>([
    [
      "a size of the scale stays beside a color",
      ["text-body", "text-text-muted"],
      "text-body text-text-muted",
    ],
    [
      "a later size of the scale replaces an earlier one",
      ["text-body", "text-small"],
      "text-small",
    ],
    [
      "a later color replaces an earlier one",
      ["text-small text-text", "text-status-error"],
      "text-small text-status-error",
    ],
  ])("%s", (_, inputs, want) => {
    expect(cn(...inputs)).toBe(want);
  });
});
