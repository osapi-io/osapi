import { beforeEach, describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { AgentState, type AgentInfo } from "@/sdk/gen/schemas";
import { WithCatalog } from "@/test/with-catalog";

const sdk =
  "@/sdk/gen/agent-management-api-agent-operations/agent-management-api-agent-operations";
const real = await import(sdk);

let agent: AgentInfo;
let calls: string[] = [];
void mock.module(sdk, () => ({
  ...real,
  getAgentDetails: async (hostname: string) => {
    calls.push(`get ${hostname}`);
    return { status: 200, data: agent };
  },
  drainAgent: async (hostname: string) => {
    calls.push(`drain ${hostname}`);
    return { status: 204, data: undefined };
  },
  undrainAgent: async (hostname: string) => {
    calls.push(`undrain ${hostname}`);
    return { status: 204, data: undefined };
  },
}));

const pkiPath = "@/sdk/gen/pki-api-pki-operations/pki-api-pki-operations";
const realPki = await import(pkiPath);
void mock.module(pkiPath, () => ({
  ...realPki,
  listPKICerts: async () => ({
    status: 200,
    data: {
      items: [
        { hostname: "web-01", name: "agent", state: "ok", days_left: 12 },
        { hostname: "web-01", name: "metrics", state: "ok", days_left: 80 },
        { hostname: "web-02", name: "agent", state: "ok", days_left: 3 },
      ],
    },
  }),
}));

const auditPath = "@/sdk/gen/audit-log-api-audit/audit-log-api-audit";
const realAudit = await import(auditPath);
const auditCalls: unknown[] = [];
void mock.module(auditPath, () => ({
  ...realAudit,
  getAuditLogs: async (params: unknown) => {
    auditCalls.push(params);
    return {
      status: 200,
      data: {
        items: [
          {
            id: "a1",
            timestamp: "2026-12-20T11:00:00Z",
            user: "alice",
            method: "POST",
            path: "/api/agent/web-01/drain",
            operation_id: "DrainAgent",
            what: "Drained agent web-01",
            response_code: 202,
            source_ip: "192.0.2.5",
            duration_ms: 3,
            roles: ["admin"],
          },
        ],
        total_items: 1,
      },
    };
  },
}));

const { AgentPage } = await import("@/pages/agent");

let allowed: string[] = [];
const auth = {
  canCall: (operation: string) => allowed.includes(operation),
} as unknown as AuthState;

function show() {
  return render(
    <MemoryRouter initialEntries={["/agents/web-01"]}>
      <AuthContext.Provider value={auth}>
        <WithCatalog>
          <Routes>
            <Route path="/agents/:hostname" element={<AgentPage />} />
          </Routes>
        </WithCatalog>
      </AuthContext.Provider>
    </MemoryRouter>,
  );
}

const base: AgentInfo = {
  hostname: "web-01",
  state: AgentState.Ready,
  machine_id: "0123456789abcdef",
  labels: { distro: "ubuntu" },
  os_info: { distribution: "Ubuntu", version: "24.04", family: "debian" },
  registered_at: "2026-12-20T09:30:00Z",
  controller_key: "SHA256:9c1f2e3d",
  controller_key_next: "SHA256:9c2e41b0",
  nats_cert_next: "SHA256:a83f61c2",
  crypto: {
    go: "go1.27.3",
    module: "v1.0.0",
    mode: "off",
    enforceable: false,
    listeners: [
      { name: "metrics", tls: true, min_version: "TLS 1.2", approved: false },
    ],
  } as AgentInfo["crypto"],
  conditions: [
    {
      type: "HighLoad",
      reason: "load 4.2 above 4.0",
      last_transition_time: "2026-12-20T10:00:00Z",
    },
  ],
  timeline: [
    { timestamp: "2026-12-20T09:00:00Z", event: "started", message: "v1" },
  ],
};

beforeEach(() => {
  agent = base;
  calls = [];
  allowed = ["GetAgentDetails", "DrainAgent", "UndrainAgent"];
});

// loaded waits for the first answer: the Overview tab shows with it.
const loaded = () => screen.findByRole("tab", { name: "Overview" });

describe("AgentPage", () => {
  test("reads the agent of the URL, and links back to the agents", async () => {
    show();
    await loaded();
    expect(screen.getByRole("heading", { name: "web-01" })).toBeTruthy();
    expect(calls).toContain("get web-01");
    expect(
      screen.getByRole("link", { name: "Agents" }).getAttribute("href"),
    ).toBe("/agents");
  });

  test.each<[string, string, () => void]>([
    [
      "Overview",
      "the fields, with the labels as chips, the keys and the TLS listeners",
      () => {
        expect(screen.getByText("0123456789abcdef")).toBeTruthy();
        expect(screen.getByText("distro:ubuntu").className).toContain("border");
        expect(screen.getByText("debian")).toBeTruthy();
        expect(
          document.querySelector('time[datetime="2026-12-20T09:30:00Z"]'),
        ).toBeTruthy();
        for (const fp of [
          "SHA256:9c1f2e3d",
          "SHA256:9c2e41b0",
          "SHA256:a83f61c2",
        ])
          expect(screen.getByText(fp)).toBeTruthy();
        expect(
          screen.getByText("metrics").closest("tr")!.textContent,
        ).toContain("TLS 1.2");
      },
    ],
    [
      "Conditions 1",
      "each condition, with its reason and its last change",
      () => {
        const row = screen.getByText("HighLoad").closest("tr")!;
        expect(within(row).getByText("load 4.2 above 4.0")).toBeTruthy();
        expect(row.querySelector("time")!.getAttribute("dateTime")).toBe(
          "2026-12-20T10:00:00Z",
        );
      },
    ],
    [
      "Timeline",
      "the timeline of the agent",
      () => expect(screen.getByText("Started")).toBeTruthy(),
    ],
    [
      "Raw",
      "the JSON of the answer",
      () => {
        const raw = screen.getByText(/"machine_id": "0123456789abcdef"/);
        expect(JSON.parse(raw.textContent!)).toEqual(base);
      },
    ],
  ])("the tab %s shows %s", async (tab, _, check) => {
    show();
    await loaded();
    fireEvent.click(screen.getByRole("tab", { name: tab }));
    check();
  });

  test.each<[string, AgentState, string[], string | null, string[]]>([
    [
      "a drain asks first",
      AgentState.Ready,
      ["GetAgentDetails", "DrainAgent"],
      "Drain",
      ["drain web-01"],
    ],
    [
      "an undrain does not ask",
      AgentState.Cordoned,
      ["GetAgentDetails", "UndrainAgent"],
      "Undrain",
      ["undrain web-01"],
    ],
    [
      "a role that may not drain has no menu",
      AgentState.Ready,
      ["GetAgentDetails"],
      null,
      [],
    ],
  ])("the action: %s", async (_, state, can, item, sent) => {
    agent = { ...base, state };
    allowed = can;
    show();
    await loaded();
    const button = screen.queryByRole("button", {
      name: item ?? /^(Drain|Undrain)$/,
    });
    if (item === null) {
      expect(button).toBeNull();
      return;
    }
    fireEvent.click(button!);
    if (item === "Drain") {
      const dialog = screen.getByRole("dialog", { name: "Drain web-01?" });
      expect(calls.filter((c) => !c.startsWith("get"))).toEqual([]);
      fireEvent.click(within(dialog).getByRole("button", { name: "Drain" }));
    }
    await screen.findByText(/accepted/);
    expect(calls.filter((c) => !c.startsWith("get"))).toEqual(sent);
  });

  test("a role that may not read the agent gets the refusal", () => {
    allowed = [];
    show();
    expect(screen.getByText("Insufficient permissions")).toBeTruthy();
    expect(calls).toEqual([]);
  });
  test("the overview has the FIPS mode and the first certificate to expire", async () => {
    agent = {
      ...base,
      fips: "off · 1 TLS listener not approved",
      crypto: { gaps: ["X25519 on :9090"] } as AgentInfo["crypto"],
    };
    allowed = ["GetAgentDetails", "ListPKICerts"];
    show();
    await loaded();
    expect(screen.getByText("FIPS off").getAttribute("title")).toBe(
      "X25519 on :9090",
    );
    const cert = await screen.findByText("agent expires in 12 days");
    expect(cert.className).toContain("text-status-error");
    expect(
      screen.getByRole("link", { name: "Certificates" }).getAttribute("href"),
    ).toBe("/certificates");
  });
  test("Timeline is the events of the agent and what people did from the audit log", async () => {
    allowed = ["GetAgentDetails", "GetAuditLogs"];
    auditCalls.length = 0;
    show();
    await loaded();
    // Overview first, then Timeline.
    expect(screen.getAllByRole("tab").map((t) => t.textContent)).toEqual([
      "Overview",
      "Timeline",
      "Conditions1",
      "Raw",
    ]);
    fireEvent.click(await screen.findByRole("tab", { name: "Timeline" }));
    expect(await screen.findByText("Drained agent web-01")).toBeTruthy();
    expect(screen.getByText("Started")).toBeTruthy();
    expect(auditCalls[0]).toMatchObject({ operation: "agent/web-01/" });
  });
});
