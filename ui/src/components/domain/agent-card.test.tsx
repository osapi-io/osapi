import { describe, expect, test } from "bun:test";
import { render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { MemoryRouter } from "react-router-dom";
import { AgentCard } from "@/components/domain/agent-card";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { AgentState, type AgentInfo } from "@/sdk/gen/schemas";
import { WithCatalog } from "@/test/with-catalog";

let allowed: string[] = [];
const auth = {
  canCall: (op: string) => allowed.includes(op),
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

const agent: AgentInfo = {
  hostname: "web-01",
  state: AgentState.Ready,
  machine_id: "0123456789abcdef",
  labels: { distro: "ubuntu" },
  fips: "off · 1 TLS listener not approved",
  fips_mode: "off",
  fips_approved: false,
  crypto: { gaps: ["X25519 on :9090"] } as AgentInfo["crypto"],
  nats: {
    url: "tls://nats.example.com:4222",
    server_name: "nats-1",
    addr: "192.0.2.10:4222",
  },
};

describe("AgentCard", () => {
  test("it has each part of the original card", () => {
    allowed = [];
    render(
      <AgentCard
        agent={agent}
        components={[
          { type: "heartbeat", status: "ok" },
          { type: "metrics", status: "error" },
        ]}
      />,
      { wrapper: Wrapper },
    );
    expect(screen.getByText("nats-1 · 192.0.2.10:4222")).toBeTruthy();
    expect(screen.getByText("distro:ubuntu")).toBeTruthy();
    expect(
      screen.getByText("FIPS off · 1 TLS listener not approved").title,
    ).toBe("X25519 on :9090");
    expect(screen.getByText("heartbeat")).toBeTruthy();
    expect(screen.getByText("metrics")).toBeTruthy();
    expect(screen.getByText("Identity")).toBeTruthy();
    expect(screen.getByText("Timeline")).toBeTruthy();
  });

  test("the hostname links the page of the agent, with →", () => {
    allowed = [];
    render(<AgentCard agent={agent} />, { wrapper: Wrapper });
    const link = screen.getByRole("link", { name: "web-01" });
    expect(link.getAttribute("href")).toBe("/agents/web-01");
    expect(link.querySelector("svg")).toBeTruthy();
  });

  test.each<[string, string[], string | null]>([
    ["a role that may drain has Drain", ["DrainAgent"], "Drain"],
    ["a role that may not has none", [], null],
  ])("%s", (_, can, button) => {
    allowed = can;
    render(<AgentCard agent={agent} />, { wrapper: Wrapper });
    expect(
      screen.queryByRole("button", { name: /Drain/ })?.textContent ?? null,
    ).toBe(button);
  });
});
