import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen } from "@testing-library/react";
import type { CatalogMethod } from "@/lib/catalog";

mock.module("@/hooks/use-secret-refs", () => ({
  useSecretRefs: () => ({ refs: [], allowed: false }),
}));

const { StepForm } = await import("@/components/domain/step-form");

const method = {
  fields: [
    {
      name: "content",
      in: "body",
      kind: "text",
      required: false,
      doc: "The whole content of the file",
    },
  ],
} as unknown as CatalogMethod;

describe("StepForm", () => {
  test("a text field is a text area that keeps its line breaks", () => {
    const onChange = mock(() => {});
    render(
      <StepForm stepId="s1" method={method} data={{}} onChange={onChange} />,
    );
    const field = screen.getByLabelText("Content (optional)");
    expect(field.tagName).toBe("TEXTAREA");
    fireEvent.change(field, { target: { value: "[Unit]\nA=1\n" } });
    expect(onChange).toHaveBeenCalledWith({ content: "[Unit]\nA=1\n" });
  });
});
