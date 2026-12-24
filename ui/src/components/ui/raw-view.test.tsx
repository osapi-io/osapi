import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { RawView } from "@/components/ui/raw-view";

describe("RawView", () => {
  test("shows the JSON, indented, and copies it", async () => {
    const writeText = mock(async (_: string) => {});
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText },
      configurable: true,
    });
    const value = { hostname: "web-01", labels: { group: "web" } };
    const { container } = render(<RawView value={value} />);
    const json = JSON.stringify(value, null, 2);
    expect(container.querySelector("pre")?.textContent).toBe(json);

    fireEvent.click(screen.getByRole("button", { name: "Copy" }));
    expect(writeText).toHaveBeenCalledWith(json);
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Copied" })).toBeDefined(),
    );
  });
});
