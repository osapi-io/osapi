import { describe, expect, test } from "bun:test";
import { render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { AgentCard } from "@/components/domain/agent-card";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { AgentState, type AgentInfo } from "@/sdk/gen/schemas";
import { WithCatalog } from "@/test/with-catalog";

const auth = { canCall: () => false } as unknown as AuthState;

function Wrapper({ children }: { children: ReactNode }) {
  return (
    <AuthContext.Provider value={auth}>
      <WithCatalog>{children}</WithCatalog>
    </AuthContext.Provider>
  );
}

const agent: AgentInfo = {
  hostname: "web-01",
  state: AgentState.Ready,
  nats: {
    url: "tls://nats.example.com:4222",
    server_name: "nats-1",
    addr: "192.0.2.10:4222",
  },
};

describe("AgentCard", () => {
  test("its NATS line names the server that the agent is on", () => {
    render(<AgentCard agent={agent} />, { wrapper: Wrapper });
    expect(screen.getByText("nats-1 · 192.0.2.10:4222")).toBeTruthy();
  });
});
