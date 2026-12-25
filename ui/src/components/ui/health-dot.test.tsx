import { describe, expect, test } from "bun:test";
import { render } from "@testing-library/react";
import { HealthDot } from "@/components/ui/health-dot";

describe("HealthDot", () => {
  test.each<[string, boolean | "ok" | "warn", string | undefined, string]>([
    ["a label shows beside the dot", "warn", "draining", "draining"],
    ["false is the error color, with its words", false, "offline", "offline"],
    ["with no label, only the dot", "ok", undefined, ""],
  ])("%s", (_, status, label, text) => {
    const { container } = render(<HealthDot status={status} label={label} />);
    expect(container.textContent).toBe(text);
    const dot = container.querySelector('[aria-hidden="true"]')!;
    expect(dot.className).toContain(
      status === "warn"
        ? "bg-status-pending"
        : status === false
          ? "bg-status-error"
          : "bg-primary",
    );
  });
});
