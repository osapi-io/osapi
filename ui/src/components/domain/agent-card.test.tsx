import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen, within } from "@testing-library/react";
import type { ReactNode } from "react";
import { MemoryRouter } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { AgentState, type AgentInfo } from "@/sdk/gen/schemas";
import { WithCatalog } from "@/test/with-catalog";

const sdk =
  "@/sdk/gen/agent-management-api-agent-operations/agent-management-api-agent-operations";
const real = await import(sdk);

let calls: string[] = [];
void mock.module(sdk, () => ({
  ...real,
  drainAgent: async (hostname: string) => {
    calls.push(`drain ${hostname}`);
    return { status: 204, data: undefined };
  },
  undrainAgent: async (hostname: string) => {
    calls.push(`undrain ${hostname}`);
    return { status: 204, data: undefined };
  },
}));

const timelinePath = "@/sdk/gen/timeline-api-timeline/timeline-api-timeline";
const realTimeline = await import(timelinePath);
let timelineCalls: unknown[] = [];
void mock.module(timelinePath, () => ({
  ...realTimeline,
  getTimeline: async (params: unknown) => {
    timelineCalls.push(params);
    return {
      status: 200,
      data: {
        items: [
          {
            time: "2026-12-20T11:00:00Z",
            kind: "audit",
            reason: "ok",
            message: "Drained agent web-01",
            object: "a1",
            actor: { kind: "user", name: "alice" },
          },
        ],
      },
    };
  },
}));

const { AgentCard } = await import("@/components/domain/agent-card");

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
  pending_changes: null,
  key_stored: false,
  verified: false,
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
          { type: "heartbeat", status: "ok", fips_approved: null },
          { type: "metrics", status: "error", fips_approved: null },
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

  test("the Timeline reads GET /api/timeline for the agent when it opens", async () => {
    allowed = ["GetTimeline"];
    timelineCalls = [];
    render(<AgentCard agent={agent} />, { wrapper: Wrapper });
    expect(timelineCalls).toEqual([]);
    fireEvent.click(screen.getByText("Timeline"));
    expect(await screen.findByText("Drained agent web-01")).toBeTruthy();
    expect(timelineCalls).toEqual([{ agent: "web-01" }]);
  });

  test("the hostname links the page of the agent, with →", () => {
    allowed = [];
    render(<AgentCard agent={agent} />, { wrapper: Wrapper });
    const link = screen.getByRole("link", { name: "web-01" });
    expect(link.getAttribute("href")).toBe("/agents/web-01");
    expect(link.querySelector("svg")).toBeTruthy();
  });

  test.each<[string, AgentState, string[], string | null, string[]]>([
    [
      "a drain asks first",
      AgentState.Ready,
      ["DrainAgent"],
      "Drain",
      ["drain web-01"],
    ],
    [
      "an undrain does not ask",
      AgentState.Cordoned,
      ["DrainAgent"],
      "Undrain",
      ["undrain web-01"],
    ],
    ["a role that may not drain has none", AgentState.Ready, [], null, []],
  ])("the action: %s", async (_, state, can, button, sent) => {
    allowed = can;
    calls = [];
    render(<AgentCard agent={{ ...agent, state }} />, { wrapper: Wrapper });
    const found = screen.queryByRole("button", { name: /^(Drain|Undrain)$/ });
    expect(found?.textContent ?? null).toBe(button);
    if (button === null) return;
    fireEvent.click(found!);
    if (button === "Drain") {
      const dialog = screen.getByRole("dialog", { name: "Drain web-01?" });
      expect(calls).toEqual([]);
      fireEvent.click(within(dialog).getByRole("button", { name: "Drain" }));
    }
    await screen.findByText(/accepted/);
    expect(calls).toEqual(sent);
  });
});
