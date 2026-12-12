import { describe, expect, mock, test } from "bun:test";
import { render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import type { StatusResponse } from "@/sdk/gen/schemas";
import { WithCatalog } from "@/test/with-catalog";

const health: StatusResponse = {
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

mock.module("@/hooks/use-vim-scroll", () => ({ useVimScroll: () => {} }));
mock.module("@/hooks/use-health", () => ({
  useHealth: () => ({ data: health, error: null, loading: false }),
}));
mock.module("@/hooks/use-agents", () => ({
  useAgents: () => ({
    agents: [],
    error: null,
    loading: false,
    refresh: () => {},
  }),
}));
mock.module("@/hooks/use-certs", () => ({
  useCerts: () => ({ certs: [], error: null }),
}));
mock.module("@/hooks/use-tls", () => ({
  useTLS: () => ({ sections: [], find: () => undefined, error: null }),
}));
mock.module("@/hooks/use-pending", () => ({
  usePending: () => ({ rows: [], find: () => [], error: null }),
}));

const { Dashboard } = await import("@/pages/dashboard");

const auth = { canCall: () => false } as unknown as AuthState;

function Wrapper({ children }: { children: ReactNode }) {
  return (
    <AuthContext.Provider value={auth}>
      <WithCatalog>{children}</WithCatalog>
    </AuthContext.Provider>
  );
}

describe("Dashboard", () => {
  test("the NATS line of the controller card names the server that the controller is on", () => {
    render(<Dashboard />, { wrapper: Wrapper });
    expect(screen.getByText("nats-1 · 192.0.2.10:4222")).toBeTruthy();
  });
});
