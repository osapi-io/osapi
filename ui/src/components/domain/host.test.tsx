import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { Host } from "@/components/domain/host";

const id = "238f027c5e1a4c0f9d3b6a7e8c1d2f30";

describe("Host", () => {
  test.each<[string, string, string | undefined, string, string | null]>([
    [
      "a machine ID with the hostname of the API shows it, with the ID in its tooltip",
      id,
      "web-01",
      "web-01",
      id,
    ],
    [
      "a key with the key name of the API shows the key name",
      `accepted.${id}`,
      "accepted.web-01",
      "accepted.web-01",
      `accepted.${id}`,
    ],
    [
      "a value with no hostname shows as it is, with no copy",
      "9a1b2c3d",
      undefined,
      "9a1b2c3d",
      null,
    ],
  ])("%s", (_, value, name, shown, tooltip) => {
    render(<Host id={value} name={name} />);
    const text = screen.getByText(shown);
    expect(text.getAttribute("title")).toBe(tooltip);
    expect(screen.queryByRole("button") !== null).toBe(tooltip !== null);
  });

  test.each<[string, string | undefined]>([
    ["with a page, the hostname links to it", "/agents/web-01"],
    ["with no page, the hostname is no link", undefined],
  ])("%s", (_, to) => {
    render(<Host id={id} name="web-01" to={to} />, { wrapper: MemoryRouter });
    expect(screen.queryByRole("link")?.getAttribute("href")).toBe(to);
    expect(screen.getByText("web-01").getAttribute("title")).toBe(id);
  });

  test("copy copies the machine ID, not the hostname", () => {
    const writeText = mock(async () => {});
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText },
      configurable: true,
    });
    render(<Host id={id} name="web-01" />);
    fireEvent.click(screen.getByRole("button", { name: `Copy ${id}` }));
    expect(writeText).toHaveBeenCalledWith(id);
  });
});
