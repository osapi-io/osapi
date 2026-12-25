import { describe, expect, test } from "bun:test";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { TextLink } from "@/components/ui/text-link";

const show = (ui: React.ReactNode) => render(<MemoryRouter>{ui}</MemoryRouter>);

describe("TextLink", () => {
  test("a page of the app is a link with →, in the same tab", () => {
    show(<TextLink to="/reconcilers">reconcilers</TextLink>);
    const a = screen.getByRole("link", { name: "reconcilers" });
    expect(a.getAttribute("href")).toBe("/reconcilers");
    expect(a.getAttribute("target")).toBeNull();
    expect(a.className).toContain("text-heading-1");
    expect(a.className).toContain("hover:underline");
    expect(a.querySelector("svg")).toBeTruthy();
  });

  test("an address outside the app opens in a new tab, with ↗", () => {
    show(<TextLink href="https://controller.example:8080" />);
    const a = screen.getByRole("link", {
      name: "https://controller.example:8080 (opens in a new tab)",
    });
    expect(a.getAttribute("target")).toBe("_blank");
    expect(a.getAttribute("rel")).toBe("noopener noreferrer");
    expect(a.querySelector("svg")).toBeTruthy();
  });

  test.each(["tls://nats.example:4222", "grpcs://tracing.example:4317"])(
    "%s is text with a copy button, not a link",
    (url) => {
      show(<TextLink href={url} />);
      expect(screen.queryByRole("link")).toBeNull();
      expect(screen.getByText(url).className).toContain("font-mono");
      expect(screen.getByRole("button", { name: `Copy ${url}` })).toBeTruthy();
    },
  );

  test("in a row with its own ›, the name has no →", () => {
    show(
      <TextLink to="/jobs/1" arrow={false}>
        job
      </TextLink>,
    );
    expect(screen.getByRole("link").querySelector("svg")).toBeNull();
  });
});
