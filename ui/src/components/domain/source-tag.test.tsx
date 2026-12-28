import { describe, expect, test } from "bun:test";
import { render, screen } from "@testing-library/react";
import { SourceTag } from "@/components/domain/source-tag";

describe("SourceTag", () => {
  test("a part of an extension has its vendor and its module@version", () => {
    render(<SourceTag source="acme github.com/acme/osapi-backup@v0.4.0" />);
    const tag = screen.getByTitle(
      "From the extension acme github.com/acme/osapi-backup@v0.4.0",
    );
    expect(tag.textContent).toBe("acmegithub.com/acme/osapi-backup@v0.4.0");
    expect(
      screen.getByText("github.com/acme/osapi-backup@v0.4.0").className,
    ).toContain("font-mono");
  });

  test("a module that the build does not name gives the vendor only", () => {
    render(<SourceTag source="acme" />);
    expect(screen.getByTitle("From the extension acme").textContent).toBe(
      "acme",
    );
  });

  test("a built-in has no tag", () => {
    const { container } = render(<SourceTag />);
    expect(container.textContent).toBe("");
  });
});
