import { describe, expect, mock, test } from "bun:test";
import { render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { MemoryRouter } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import type { Check, StatusResponse } from "@/sdk/gen/schemas";
import { WithCatalog } from "@/test/with-catalog";

let health: StatusResponse = {
  status: "ok",
  version: "1.0.0",
  uptime: "1h",
  consumers: 0,
  checks: [{ name: "nats", status: "ok" }],
  registry: [
    {
      type: "controller",
      hostname: "hub",
      status: "ok",
      nats: {
        url: "tls://nats.example.com:4222",
        server_name: "nats-1",
        addr: "192.0.2.10:4222",
      },
    },
  ],
};

void mock.module("@/hooks/use-vim-scroll", () => ({ useVimScroll: () => {} }));
void mock.module("@/hooks/use-health", () => ({
  useHealth: () => ({ data: health, error: null, loading: false }),
}));
void mock.module("@/hooks/use-agents", () => ({
  useAgents: () => ({
    agents: [],
    error: null,
    loading: false,
    refresh: () => {},
  }),
}));
void mock.module("@/hooks/use-certs", () => ({
  useCerts: () => ({ certs: [], error: null }),
}));
void mock.module("@/hooks/use-tls", () => ({
  useTLS: () => ({ sections: [], find: () => undefined, error: null }),
}));
void mock.module("@/hooks/use-pending", () => ({
  usePending: () => ({ rows: [], find: () => [], error: null }),
}));

const { Dashboard } = await import("@/pages/dashboard");

let allowed: string[] = [];
const auth = {
  canCall: (operation: string) => allowed.includes(operation),
} as unknown as AuthState;

function Wrapper({ children }: { children: ReactNode }) {
  return (
    <MemoryRouter>
      <AuthContext.Provider value={auth}>
        <WithCatalog>{children}</WithCatalog>
      </AuthContext.Provider>
    </MemoryRouter>
  );
}

describe("Dashboard", () => {
  test("the NATS line of the controller card names the server that the controller is on", () => {
    render(<Dashboard />, { wrapper: Wrapper });
    expect(screen.getByText("nats-1 · 192.0.2.10:4222")).toBeTruthy();
  });

  test.each<[string, Check, string[], string, string]>([
    [
      "an error is red, and the top line tells it",
      {
        name: "reconcilers",
        status: "error",
        error: "1 has an error: hostname",
      },
      ["GetReconcilers"],
      "text-status-error",
      "Some components are not healthy",
    ],
    [
      "a pause is amber, and the top line stays healthy",
      { name: "reconcilers", status: "paused", error: "1 paused: nats-cert" },
      ["GetReconcilers"],
      "text-status-pending",
      "All components healthy",
    ],
    [
      "a role that does not list the reconcilers gets no link",
      { name: "reconcilers", status: "paused", error: "1 paused: nats-cert" },
      [],
      "text-status-pending",
      "All components healthy",
    ],
  ])("the row of the reconcilers: %s", (_, check, can, color, top) => {
    allowed = can;
    health = {
      ...health,
      status: check.status === "error" ? "degraded" : "ok",
      checks: [check],
    };
    render(<Dashboard />, { wrapper: Wrapper });
    expect(screen.getByText(check.status).className).toContain(color);
    expect(screen.getByTitle(check.error!).className).toContain(color);
    expect(
      screen
        .queryByRole("link", { name: "reconcilers" })
        ?.getAttribute("href") ?? null,
    ).toBe(can.length > 0 ? "/admin/reconcilers" : null);
    expect(screen.getByText("reconcilers")).toBeTruthy();
    expect(screen.getByText(top)).toBeTruthy();
  });
});
