import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen } from "@testing-library/react";
import { ErrorBanner } from "@/components/ui/error-banner";

describe("ErrorBanner", () => {
  test.each<[string, boolean]>([
    ["with onRetry, a Retry button calls it", true],
    ["without onRetry, it has no button", false],
  ])("%s", (_, retry) => {
    const onRetry = mock(() => {});
    render(
      <ErrorBanner message="down" onRetry={retry ? onRetry : undefined} />,
    );
    expect(screen.getByRole("alert").textContent).toContain("down");
    const button = screen.queryByRole("button", { name: "Retry" });
    expect(button !== null).toBe(retry);
    if (button) fireEvent.click(button);
    expect(onRetry).toHaveBeenCalledTimes(retry ? 1 : 0);
  });
});
