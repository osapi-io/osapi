import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen } from "@testing-library/react";
import type { CatalogMethod } from "@/lib/catalog";
import { splitRefusal } from "@/lib/refusal";

void mock.module("@/hooks/use-secret-refs", () => ({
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

  test("a refusal of the API shows at its field", () => {
    const update = {
      fields: [
        { name: "name", in: "body", kind: "string", required: true },
        { name: "note", in: "body", kind: "string", required: false },
      ],
    } as unknown as CatalogMethod;
    const { fields } = splitRefusal(
      "Body.name: web-01 is a name of machine m-2 (rule free_hostname) (invalid_request)",
      update.fields.map((f) => f.name),
    );
    render(
      <StepForm
        stepId="s2"
        method={update}
        data={{ name: "web-01" }}
        errors={fields}
        onChange={() => {}}
      />,
    );
    const alert = screen.getByRole("alert");
    expect(alert.textContent).toBe("web-01 is a name of machine m-2");
    expect(alert.parentElement?.contains(screen.getByLabelText("Name"))).toBe(
      true,
    );
  });
});
