import { beforeEach, describe, expect, mock, test } from "bun:test";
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

// base is the answer of the API: it orders the certificates, the first to
// expire first, and counts them.
const base = {
  items: [
    cert("old", -2, "expired"),
    cert("nats", 5, "soon"),
    // The API says soon at 30 days or less.
    cert("nats-metrics", 30, "soon"),
    cert("api", 89, "ok"),
    { ...cert("ca", 1824, "ok"), source: "cert_file" },
    cert("agent", undefined, "unknown", "not made"),
  ],
  expiry_counts: { ok: 2, soon: 2, expired: 1, unknown: 1 },
};
let list = base;

const path = "@/sdk/gen/pki-api-pki-operations/pki-api-pki-operations";
const real = await import(path);
void mock.module(path, () => ({
  ...real,
  listPKICerts: async () => ({ status: 200, data: list }),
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
  beforeEach(() => {
    list = base;
  });

  test("the rows of the API, with its expiry", async () => {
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

  test("the component links to the page of its process", async () => {
    list = {
      ...base,
      items: [
        cert("api", 89, "ok"),
        { ...cert("nats", 5, "soon"), component: "nats" },
        { ...cert("agent", 9, "ok"), component: "agent", hostname: "web-01" },
      ],
    };
    show();
    await screen.findByText("api");
    expect(
      screen
        .getAllByRole("row")
        .slice(1)
        .map((r) => within(r).getAllByRole("cell")[3])
        .map((c) => within(c).getByRole("link").getAttribute("href")),
    ).toEqual(["/controller/hub", "/nats/hub", "/agents/web-01"]);
  });

  test("the rows keep the order of the API: the page does not sort", async () => {
    list = { ...base, items: [...base.items].reverse() };
    show();
    await screen.findByText("api");
    expect(rows().map((r) => r[1])).toEqual([
      "agent",
      "ca",
      "api",
      "nats-metrics",
      "nats",
      "old",
    ]);
  });

  test("the source is in words", async () => {
    show();
    const row = (await screen.findByText("ca")).closest("tr")!;
    expect(row.textContent).toContain("from a file");
    expect(row.textContent).not.toContain("cert_file");
  });

  test("a status chip has the count of the API, and filters", async () => {
    // 7, not the 2 rows that are soon: the page does not count the rows.
    list = { ...base, expiry_counts: { ...base.expiry_counts, soon: 7 } };
    show();
    const soon = await screen.findByRole("button", { name: /^Soon/ });
    expect(soon.textContent).toContain("7");
    fireEvent.click(soon);
    expect(rows().map((r) => r[1])).toEqual(["nats", "nats-metrics"]);
  });
});
