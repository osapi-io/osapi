import { describe, expect, test } from "bun:test";
import { render, screen, within } from "@testing-library/react";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { EndpointMethodCard } from "@/components/domain/endpoint-method-card";
import { greetGroup } from "@/test/endpoint";

const [list, send] = greetGroup.methods;

function show(method: typeof list, perms: string[]) {
  const auth = {
    role: { name: "r", label: "operator", permissions: new Set(perms) },
    can: (p: string) => perms.includes(p),
  } as unknown as AuthState;
  render(
    <AuthContext.Provider value={auth}>
      <EndpointMethodCard method={method} />
    </AuthContext.Provider>,
  );
}

describe("EndpointMethodCard", () => {
  test("the card has the route, the doc, the operation and the permission that the role has", () => {
    show(list, ["acme.greet:read"]);
    expect(screen.getByRole("heading").textContent).toBe("GET /api/acme.greet");
    expect(screen.getByText("Each greeting that the host keeps.")).toBeTruthy();
    expect(screen.getByText("GetAcmeGreetList")).toBeTruthy();
    expect(screen.getByText(/your role, operator,/).textContent).toBe(
      "your role, operator, has it",
    );
  });

  test("a permission that the role lacks says so", () => {
    show(send, []);
    expect(screen.getByText(/your role, operator,/).textContent).toBe(
      "your role, operator, does not have it",
    );
  });

  test("each input field has its place, its kind, a mark when required and its options", () => {
    show(send, []);
    const name = screen.getByText("name").closest("tr")!;
    expect(within(name).getByTitle("Required")).toBeTruthy();
    expect(name.textContent).toContain("path");
    const tone = screen.getByText("tone").closest("tr")!;
    expect(within(tone).queryByTitle("Required")).toBeNull();
    expect(tone.textContent).toContain("How it sounds. One of warm, plain.");
  });

  test("the output has each field with its label", () => {
    show(list, []);
    expect(screen.getByText("greeting").closest("tr")!.textContent).toContain(
      "Greeting",
    );
  });

  test("a method that answers no field says so", () => {
    show(send, []);
    expect(screen.getByText("It answers no fields.")).toBeTruthy();
  });
});
