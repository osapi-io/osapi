import { describe, expect, test } from "bun:test";
import { render } from "@testing-library/react";
import { StatusIcon } from "@/components/ui/status-icon";
import { RowStatus } from "@/sdk/gen/schemas";

describe("StatusIcon", () => {
  test("each status has its icon and color", () => {
    const cases: [RowStatus, string][] = [
      [RowStatus.ok, "text-primary"],
      [RowStatus.failed, "text-status-error"],
      [RowStatus.skipped, "text-text-muted"],
      // A read that found no item is an answer, in amber, not muted as skipped.
      [RowStatus.not_found, "text-status-pending"],
      [RowStatus.timeout, "text-status-error"],
      [RowStatus.pending, "text-status-pending"],
    ];
    for (const [status, color] of cases) {
      const { container, unmount } = render(<StatusIcon status={status} />);
      const icon = container.querySelector("svg");
      expect(icon?.getAttribute("class") ?? `no icon for ${status}`).toContain(
        color,
      );
      unmount();
    }
  });
});
