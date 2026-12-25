import { describe, expect, test } from "bun:test";
import { render, screen } from "@testing-library/react";
import { Trash2 } from "lucide-react";
import { IconButton } from "@/components/ui/icon-button";

describe("IconButton", () => {
  test("its label names it and is its tooltip", () => {
    render(<IconButton icon={Trash2} label="Delete key" />);
    const button = screen.getByRole("button", { name: "Delete key" });
    expect(button.getAttribute("title")).toBe("Delete key");
    expect(button.getAttribute("type")).toBe("button");
  });

  test("a disabled one is at half opacity, with no pointer", () => {
    render(<IconButton icon={Trash2} label="Delete key" disabled />);
    const button = screen.getByRole("button", { name: "Delete key" });
    expect(button.hasAttribute("disabled")).toBe(true);
    expect(button.className).toContain("disabled:opacity-50");
    expect(button.className).toContain("disabled:cursor-not-allowed");
  });
});
