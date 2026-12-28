import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { WithCatalog } from "@/test/with-catalog";

const algorithms = (approved: boolean) => [
  {
    name: "Certificates",
    algorithm: "ECDSA P-256",
    approved: true,
    only_mode: true,
    standard: "FIPS 186-5",
    verdict: "approved in FIPS mode",
  },
  approved
    ? {
        name: "TLS key exchange",
        algorithm: "SecP256r1MLKEM768",
        approved,
        only_mode: approved,
        standard: "FIPS 203, SP 800-56A",
        verdict: "approved in FIPS mode",
      }
    : {
        name: "TLS key exchange",
        algorithm: "X25519",
        approved,
        only_mode: approved,
        reason: "X25519 is not approved",
        verdict: "not approved in FIPS mode",
      },
];

// A section of pki tls list, with the FIPS fields that the API gives.
const section = (
  component: string,
  hostname: string,
  mode: string,
  approved: boolean,
  reasons: string[] = [],
) => ({
  component,
  hostname,
  summary: `FIPS ${mode}`,
  fips: mode,
  expiry: "ok",
  fips_mode: mode,
  fips_approved: approved,
  module: "v1.26.0",
  go: "go1.26.0",
  reasons,
  algorithms: algorithms(approved),
});

const pkiPath = "@/sdk/gen/pki-api-pki-operations/pki-api-pki-operations";
const realPki = await import(pkiPath);
void mock.module(pkiPath, () => ({
  ...realPki,
  listPKITLS: async () => ({
    status: 200,
    data: {
      items: [
        section("controller", "hub", "on", true),
        {
          ...section("nats", "hub", "on", true),
          algorithms: [
            ...algorithms(true),
            {
              name: "JetStream store",
              algorithm: "AES-256-GCM (nats-server)",
              approved: true,
              only_mode: false,
              standard: "FIPS 197, SP 800-38D",
              verdict: "approved in FIPS mode but refused in only mode",
            },
          ],
        },
        section("agent", "web-01", "off", false, ["mode off"]),
        { ...section("agent", "web-02", "on", true), module: "latest" },
        // In mode on, a listener that is not approved: not approved.
        {
          ...section("agent", "web-04", "on", true),
          fips_approved: false,
          reasons: ["the api listener is not approved"],
        },
        // A process that reports no crypto has no FIPS mode, and no row.
        {
          component: "agent",
          hostname: "web-03",
          summary: "FIPS unknown",
          fips: "",
          expiry: "unknown",
        },
      ],
    },
  }),
}));

const { Crypto } = await import("@/pages/crypto");

const auth = {
  canCall: (op: string) => op === "ListPKITLS",
} as unknown as AuthState;

function show() {
  render(
    <MemoryRouter>
      <AuthContext.Provider value={auth}>
        <WithCatalog>
          <Crypto />
        </WithCatalog>
      </AuthContext.Provider>
    </MemoryRouter>,
  );
}

const cells = (table: HTMLElement) =>
  within(table)
    .getAllByRole("row")
    .slice(1)
    .map((r) =>
      within(r)
        .getAllByRole("cell")
        .map((c) => c.textContent),
    );

describe("Crypto", () => {
  test("the line counts the processes that fips_approved says, with the module", async () => {
    show();
    expect(
      await screen.findByText(
        "3 of 5 processes use approved algorithms in FIPS mode · Go Cryptographic Module v1.26.0, and the toolchain's, not frozen",
      ),
    ).toBeTruthy();
    expect(screen.queryByText(/certified/i)).toBeNull();
    // The Module column names the module of the toolchain in words.
    expect(screen.getByText("toolchain module (not frozen)")).toBeTruthy();
  });

  test("the processes first, in groups by kind, a process not approved first", async () => {
    show();
    await screen.findByText(/3 of 5 processes/);
    const [processes] = screen.getAllByRole("table");
    expect(cells(processes).map((r) => r.slice(0, 2))).toEqual([
      ["Controller · 1"],
      ["FIPS on", "hub"],
      ["NATS · 1"],
      ["FIPS on", "hub"],
      ["Agent · 3"],
      ["FIPS off", "web-01"],
      ["FIPS on", "web-04"],
      ["FIPS on", "web-02"],
    ]);
  });

  test("each process row opens the page of its process, with → at its end", async () => {
    show();
    await screen.findByText(/3 of 5 processes/);
    const [processes] = screen.getAllByRole("table");
    const rows = within(processes)
      .getAllByRole("row")
      .filter((r) => within(r).queryByRole("link"));
    expect(
      rows.map((r) => within(r).getByRole("link").getAttribute("href")),
    ).toEqual([
      "/controller/hub",
      "/nats/hub",
      "/agents/web-01",
      "/agents/web-04",
      "/agents/web-02",
    ]);
    for (const r of rows) {
      expect(r.tabIndex).toBe(0);
      expect(r.querySelector(".lucide-arrow-right")).toBeTruthy();
    }
  });

  test("Where links the controller and NATS to their pages", async () => {
    show();
    await screen.findByText(/3 of 5 processes/);
    const [, uses] = screen.getAllByRole("table");
    const hrefs = within(uses)
      .getAllByRole("link")
      .map((a) => a.getAttribute("href"));
    expect(new Set(hrefs)).toEqual(new Set(["/controller/hub", "/nats/hub"]));
  });

  test("a chip filters the processes that fips_approved says are approved, or not", async () => {
    show();
    await screen.findByText(/3 of 5 processes/);
    expect(screen.getByRole("button", { name: /^All/ }).textContent).toBe(
      "All5",
    );
    expect(
      screen.getByRole("button", { name: /^Approved in FIPS mode/ })
        .textContent,
    ).toBe("Approved in FIPS mode3");
    fireEvent.click(
      screen.getByRole("button", { name: /^Not approved in FIPS mode/ }),
    );
    const [processes] = screen.getAllByRole("table");
    expect(cells(processes).map((r) => r[1] ?? r[0])).toEqual([
      "Agent · 2",
      "web-01",
      "web-04",
    ]);
    // Why not in FIPS mode is the reasons of the section of pki tls.
    expect(cells(processes)[1].slice(0, 5)).toEqual([
      "FIPS off",
      "web-01",
      "v1.26.0",
      "go1.26.0",
      "mode off",
    ]);
  });

  test("then each use with the verdict and the standard of the API, in the tone of its verdict, red first", async () => {
    show();
    await screen.findByText(/3 of 5 processes/);
    const [, uses] = screen.getAllByRole("table");
    expect(cells(uses)).toEqual([
      [
        "not approved in FIPS mode",
        "TLS key exchange",
        "X25519",
        "-",
        "1 agent",
      ],
      [
        "approved in FIPS mode but refused in only mode",
        "JetStream store",
        "AES-256-GCM (nats-server)",
        "FIPS 197, SP 800-38D",
        "NATS on hub",
      ],
      [
        "approved in FIPS mode",
        "Certificates",
        "ECDSA P-256",
        "FIPS 186-5",
        "Controller on hub, NATS on hub, 3 agents",
      ],
      [
        "approved in FIPS mode",
        "TLS key exchange",
        "SecP256r1MLKEM768",
        "FIPS 203, SP 800-56A",
        "Controller on hub, NATS on hub, 2 agents",
      ],
    ]);
    const tone = (verdict: string) =>
      within(uses).getAllByText(verdict)[0].className;
    expect(tone("not approved in FIPS mode")).toContain("text-status-error");
    expect(tone("approved in FIPS mode but refused in only mode")).toContain(
      "text-status-pending",
    );
    expect(tone("approved in FIPS mode")).toContain("text-primary");
  });

  test("Show details opens the four parts that explain the page", async () => {
    show();
    await screen.findByText(/3 of 5 processes/);
    expect(screen.queryByText(/NATS runs inside/)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Show details" }));
    for (const title of [
      "What FIPS 140-3 means here",
      "What makes osapi compliant",
      "How the data is protected, NATS as the transport",
      "Post-quantum, today and next",
    ])
      expect(screen.getByRole("heading", { name: title })).toBeTruthy();
    expect(screen.getByText(/NATS runs inside/)).toBeTruthy();
    expect(screen.queryByText(/certified|validated/i)).toBeNull();
    // The module of each process, from the API, not a copy in the page.
    expect(
      screen.getByText(
        /The processes link the Go Cryptographic Module v1\.26\.0, and the toolchain's, not frozen\./,
      ),
    ).toBeTruthy();
    expect(screen.queryByText(/osapi-fips/)).toBeNull();
  });
});
