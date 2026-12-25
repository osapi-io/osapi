import { describe, expect, test } from "bun:test";
import { render, screen } from "@testing-library/react";
import { StatusBadge } from "@/components/ui/status-badge";
import { WithCatalog } from "@/test/with-catalog";

describe("StatusBadge", () => {
  test.each<[string, string, string]>([
    ["ready", "Ready", "text-primary"],
    ["healthy", "Healthy", "text-primary"],
    ["ok", "Ok", "text-primary"],
    ["paused", "Paused", "text-status-pending"],
    ["soon", "Soon", "text-status-pending"],
    ["requeue", "Requeue", "text-status-pending"],
    ["failed", "Failed", "text-status-error"],
    ["expired", "Expired", "text-status-error"],
    ["unknown", "Unknown", "text-text-muted"],
  ])("%s is %s in its tone", (status, word, color) => {
    render(
      <WithCatalog>
        <StatusBadge status={status} />
      </WithCatalog>,
    );
    expect(screen.getByText(word).className).toContain(color);
  });

  test("a word of two parts is one capitalized phrase", () => {
    render(
      <WithCatalog>
        <StatusBadge status="partial_failure" />
      </WithCatalog>,
    );
    expect(screen.getByText("Partial failure")).toBeTruthy();
  });
});
