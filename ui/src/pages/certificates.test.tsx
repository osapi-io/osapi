import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { WithCatalog } from "@/test/with-catalog";

const cert = (
  name: string,
  days: number | undefined,
  expiry: string,
  state = "ok",
) => ({
  component: "controller",
  hostname: "hub",
  name,
  file: `/etc/osapi/${name}.crt`,
  source: "self-signed",
  state,
  days_left: days,
  expiry,
});

const path = "@/sdk/gen/pki-api-pki-operations/pki-api-pki-operations";
const real = await import(path);
void mock.module(path, () => ({
  ...real,
  listPKICerts: async () => ({
    status: 200,
    data: {
      items: [
        cert("api", 89, "ok"),
        { ...cert("ca", 1824, "ok"), source: "cert_file" },
        cert("nats", 5, "soon"),
        // The API says soon at 30 days or less.
        cert("nats-metrics", 30, "soon"),
        cert("old", -2, "expired"),
        cert("agent", undefined, "unknown", "not made"),
      ],
    },
  }),
}));

const { Certificates } = await import("@/pages/certificates");

const auth = {
  canCall: (op: string) => op === "ListPKICerts",
} as unknown as AuthState;

function show() {
  render(
    <MemoryRouter>
      <AuthContext.Provider value={auth}>
        <WithCatalog>
          <Certificates />
        </WithCatalog>
      </AuthContext.Provider>
    </MemoryRouter>,
  );
}

const rows = () =>
  screen
    .getAllByRole("row")
    .slice(1)
    .map((r) => {
      const c = within(r).getAllByRole("cell");
      return [c[0].textContent, c[1].textContent, c[4].textContent];
    });

describe("Certificates", () => {
  test("the expiry of the API first, the first to expire first", async () => {
    show();
    await screen.findByText("api");
    expect(rows()).toEqual([
      ["Expired", "old", "2 days ago"],
      ["Soon", "nats", "in 5 days"],
      ["Soon", "nats-metrics", "in 30 days"],
      ["Ok", "api", "in 89 days"],
      ["Ok", "ca", "in 4 years"],
      ["Unknown", "agent", "-"],
    ]);
  });

  test("the source is in words", async () => {
    show();
    const row = (await screen.findByText("ca")).closest("tr")!;
    expect(row.textContent).toContain("from a file");
    expect(row.textContent).not.toContain("cert_file");
  });

  test("a status chip filters", async () => {
    show();
    fireEvent.click(await screen.findByRole("button", { name: /^Soon/ }));
    expect(rows().map((r) => r[1])).toEqual(["nats", "nats-metrics"]);
  });
});
