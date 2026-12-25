import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { WithCatalog } from "@/test/with-catalog";

const report = (mode: string, approved: boolean, gaps: string[] = []) => ({
  mode,
  module: "v1.26.0",
  go: "go1.26.0",
  enforceable: approved,
  gaps,
  algorithms: [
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
  ],
});

// An entry of the registry, with the FIPS fields that the API gives.
const entry = (
  type: string,
  hostname: string,
  mode: string,
  approved: boolean,
  gaps: string[] = [],
) => ({
  type,
  hostname,
  fips_mode: mode,
  fips_approved: approved,
  crypto: report(mode, approved, gaps),
});

const healthPath = "@/sdk/gen/health-check-api-health/health-check-api-health";
const realHealth = await import(healthPath);
void mock.module(healthPath, () => ({
  ...realHealth,
  getHealthStatus: async () => ({
    status: 200,
    data: {
      status: "ok",
      registry: [
        entry("controller", "hub", "on", true),
        entry("nats", "hub", "on", true),
        entry("agent", "web-01", "off", false, ["mode off"]),
        {
          ...entry("agent", "web-02", "on", true),
          crypto: { ...report("on", true), module: "latest" },
        },
      ],
    },
  }),
}));

const { Crypto } = await import("@/pages/crypto");

const auth = {
  canCall: (op: string) => op === "GetHealthStatus",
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
        "3 of 4 processes use approved algorithms in FIPS mode · Go Cryptographic Module v1.26.0, and the toolchain's, not frozen",
      ),
    ).toBeTruthy();
    expect(screen.queryByText(/certified/i)).toBeNull();
    // The Module column names the module of the toolchain in words.
    expect(screen.getByText("toolchain module (not frozen)")).toBeTruthy();
  });

  test("the processes first, in groups by kind, a process not in FIPS mode first", async () => {
    show();
    await screen.findByText(/3 of 4 processes/);
    const [processes] = screen.getAllByRole("table");
    expect(cells(processes).map((r) => r.slice(0, 2))).toEqual([
      ["Controller · 1"],
      ["FIPS on", "hub"],
      ["NATS · 1"],
      ["FIPS on", "hub"],
      ["Agent · 2"],
      ["FIPS off", "web-01"],
      ["FIPS on", "web-02"],
    ]);
  });

  test("a chip filters the processes in FIPS mode, or not", async () => {
    show();
    await screen.findByText(/3 of 4 processes/);
    expect(screen.getByRole("button", { name: /^All/ }).textContent).toBe(
      "All4",
    );
    fireEvent.click(screen.getByRole("button", { name: /^Not in FIPS mode/ }));
    const [processes] = screen.getAllByRole("table");
    expect(cells(processes).map((r) => r[1] ?? r[0])).toEqual([
      "Agent · 1",
      "web-01",
    ]);
  });

  test("then each use with the verdict and the standard of the API, the ones not approved first", async () => {
    show();
    await screen.findByText(/3 of 4 processes/);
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
        "approved in FIPS mode",
        "Certificates",
        "ECDSA P-256",
        "FIPS 186-5",
        "Controller on hub, NATS on hub, 2 agents",
      ],
      [
        "approved in FIPS mode",
        "TLS key exchange",
        "SecP256r1MLKEM768",
        "FIPS 203, SP 800-56A",
        "Controller on hub, NATS on hub, 1 agent",
      ],
    ]);
  });

  test("Show details opens the four parts that explain the page", async () => {
    show();
    await screen.findByText(/3 of 4 processes/);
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
    expect(
      screen.getByText(/The osapi build links the module v1\.26\.0/),
    ).toBeTruthy();
    expect(screen.queryByText(/osapi-fips/)).toBeNull();
  });
});
