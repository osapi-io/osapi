import { describe, expect, test } from "bun:test";
import { render, screen } from "@testing-library/react";
import { KindLegend, KindMark } from "@/components/domain/method-kind";
import { MethodKind } from "@/lib/catalog";

describe("KindMark", () => {
  test.each<[MethodKind, string, string]>([
    [MethodKind.read, "R", "Read: changes nothing on the host"],
    [MethodKind.write, "W", "Write: changes what the host is configured to be"],
    [
      MethodKind.action,
      "A",
      "Action: makes something happen, such as a restart",
    ],
  ])("a %s mark tells what it does in its tooltip", (kind, letter, meaning) => {
    render(<KindMark kind={kind} />);
    expect(screen.getByText(letter).getAttribute("title")).toBe(meaning);
  });
});

describe("KindLegend", () => {
  test("it names each letter, with its meaning, at the small size", () => {
    render(<KindLegend />);
    for (const word of ["Read", "Write", "Action"]) {
      const label = screen.getByText(word);
      expect(label.getAttribute("title")).toStartWith(`${word}: `);
      expect(label.className).toContain("text-small");
    }
  });
});
