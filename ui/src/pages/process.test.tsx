import { afterAll, describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { WithCatalog } from "@/test/with-catalog";
import type {
  ComponentEvent,
  Event,
  PKINATSCertRotation,
  StatusResponse,
} from "@/sdk/gen/schemas";

const health: StatusResponse = {
  status: "ok",
  version: "v0.2.1-0.20261119003517-f6bc5af55ceb",
  uptime: "3h",
  consumers: 0,
  checks: [{ name: "reconcilers", status: "ok" }],
  nats: { url: "tls://hub:4222", version: "2.12.1" },
  registry: [
    {
      type: "controller",
      hostname: "hub",
      status: "ok",
      age: "3h",
      version: "v0.2.1-0.20261119003517-f6bc5af55ceb",
      fips: "off",
      fips_approved: false,
      components: [
        {
          type: "api",
          status: "ok",
          address: "0.0.0.0:8080",
          fips_approved: null,
        },
      ],
    },
    {
      type: "nats",
      hostname: "hub",
      status: "ok",
      age: "3h",
      fips_approved: null,
      components: [
        {
          type: "server",
          status: "error",
          error: "no route to the leaf",
          fips_approved: null,
        },
      ],
    },
  ],
};

// bun keeps a module mock for the whole run, so the fake calls the real one
// outside the tests of this file.
let faking = false;
const healthPath = "@/sdk/gen/health-check-api-health/health-check-api-health";
const healthApi = await import(healthPath);
// The timeline of each process, as the API filters it by component.
const events: ComponentEvent[] = [
  {
    time: "2026-12-20T10:03:00Z",
    component: "controller",
    host: "hub",
    event: "lease_taken",
    message: "hostname",
  },
  {
    time: "2026-12-20T10:01:00Z",
    component: "controller",
    host: "hub",
    event: "started",
    message: "Started version v1.4.0",
  },
  {
    time: "2026-12-20T10:00:00Z",
    component: "nats",
    host: "hub",
    event: "cert_rotated",
    message: "previous=ab12 current=cd34",
  },
];
const getHealthTimeline = mock(
  async (params?: { component?: string; host?: string }) => ({
    status: 200,
    data: { items: events.filter((e) => e.component === params?.component) },
  }),
);
void mock.module(healthPath, () => ({
  ...healthApi,
  getHealthStatus: (...args: unknown[]) =>
    faking
      ? Promise.resolve({ status: 200, data: health })
      : (healthApi.getHealthStatus as (...a: unknown[]) => unknown)(...args),
  getHealthTimeline: (...args: unknown[]) =>
    faking
      ? getHealthTimeline(...(args as [{ component?: string }]))
      : (healthApi.getHealthTimeline as (...a: unknown[]) => unknown)(...args),
}));

const rotation: PKINATSCertRotation = {
  current: "SHA256:4b7d20e1",
  next: "SHA256:a83f61c2",
  started_at: "2026-12-20T10:00:00Z",
  switch_by: "2026-12-21T10:00:00Z",
  agents: [
    { hostname: "web-01", machine_id: "d530664edc1c431e", has_next: true },
  ],
};
let rotationCalls: string[] = [];
const pkiPath = "@/sdk/gen/pki-api-pki-operations/pki-api-pki-operations";
const pki = await import(pkiPath);
const fakeRotation =
  (name: string) =>
  (...args: unknown[]) => {
    if (!faking) return (pki[name] as (...a: unknown[]) => unknown)(...args);
    rotationCalls.push(name);
    return Promise.resolve({ status: 200, data: rotation });
  };
void mock.module(pkiPath, () => ({
  ...pki,
  getPKIKeyRotation: fakeRotation("getPKIKeyRotation"),
  getPKINATSCertRotation: fakeRotation("getPKINATSCertRotation"),
}));

// The changes of each process, as GET /api/timeline gives them.
const change = (e: Partial<Event>): Event => ({
  time: "2026-12-20T10:00:00Z",
  kind: "audit",
  reason: "cert.create",
  message: "",
  object: "e",
  actor: { kind: "system", name: "controller" },
  ...e,
});
const changes: Record<string, Event[]> = {
  controller: [
    change({
      time: "2026-12-20T10:03:00Z",
      message: "Made a certificate api",
      object: "api",
    }),
    change({
      time: "2026-12-20T10:01:00Z",
      reason: "ok",
      message: "Started the rotation of the key",
      object: "person",
      actor: { kind: "user", name: "alice@example.com" },
    }),
  ],
  nats: [
    change({
      reason: "cert.switch",
      message: "Switched a certificate nats",
      object: "nats",
    }),
  ],
};
const timelinePath = "@/sdk/gen/timeline-api-timeline/timeline-api-timeline";
const realTimeline = await import(timelinePath);
const getTimeline = mock(async (params: { component: string }) => ({
  status: 200,
  data: { items: changes[params.component] ?? [] },
}));
void mock.module(timelinePath, () => ({ ...realTimeline, getTimeline }));

const { ProcessPage } = await import("@/pages/process");

let allowed: string[] = [];
const auth = {
  canCall: (op: string) => allowed.includes(op),
} as unknown as AuthState;

function renderPage(path: string) {
  render(
    <MemoryRouter initialEntries={[path]}>
      <AuthContext.Provider value={auth}>
        <WithCatalog>
          <Routes>
            <Route
              path="/controller/:host"
              element={<ProcessPage kind="controller" />}
            />
            <Route path="/nats/:host" element={<ProcessPage kind="nats" />} />
          </Routes>
        </WithCatalog>
      </AuthContext.Provider>
    </MemoryRouter>,
  );
}

const tabs = () => screen.getAllByRole("tab").map((t) => t.textContent);

describe("ProcessPage", () => {
  afterAll(() => {
    faking = false;
  });

  test("the controller: its card in full, and the short version with the full one on hover", async () => {
    faking = true;
    allowed = ["GetHealthStatus", "GetReconcilers"];
    renderPage("/controller/hub");
    expect(
      await screen.findByRole("heading", { level: 1, name: "hub" }),
    ).toBeTruthy();
    const short = await screen.findAllByText("v0.2.1");
    expect(short[0].getAttribute("title")).toBe(
      "v0.2.1-0.20261119003517-f6bc5af55ceb",
    );
    expect(screen.getByText("0.0.0.0:8080")).toBeTruthy();
    // age is the time since the process started, not the uptime of the host.
    expect(screen.getByText(/^age 3h/)).toBeTruthy();
    expect(screen.getByText("Age:")).toBeTruthy();
    expect(screen.queryByText("Up:")).toBeNull();
    expect(
      screen.getByRole("link", { name: /reconcilers/ }).getAttribute("href"),
    ).toBe("/reconcilers");
    expect(tabs()).toEqual(["Overview", "Raw"]);
  });

  test("a NATS server shows each part with its error", async () => {
    faking = true;
    allowed = ["GetHealthStatus"];
    renderPage("/nats/hub");
    expect(await screen.findByText("no route to the leaf")).toBeTruthy();
    expect(screen.getByText(/2\.12\.1/)).toBeTruthy();
    expect(screen.getByText("tls://hub:4222")).toBeTruthy();
  });

  test.each<[string, string, string, string]>([
    [
      "/controller/hub",
      "GetPKIKeyRotation",
      "getPKIKeyRotation",
      "Controller key",
    ],
    [
      "/nats/hub",
      "GetPKINATSCertRotation",
      "getPKINATSCertRotation",
      "NATS certificate",
    ],
  ])(
    "%s shows its rotation and each agent that the switch waits for",
    async (path, op, call, title) => {
      faking = true;
      rotationCalls = [];
      allowed = ["GetHealthStatus", op];
      renderPage(path);
      expect(await screen.findByText(title)).toBeTruthy();
      expect(screen.getByText("SHA256:4b7d20e1")).toBeTruthy();
      expect(screen.getByText("SHA256:a83f61c2")).toBeTruthy();
      const row = screen.getByRole("link", { name: "web-01" }).closest("tr")!;
      expect(row.textContent).toContain("yes");
      expect(new Set(rotationCalls)).toEqual(new Set([call]));
    },
  );

  test("a host with no such process says so", async () => {
    faking = true;
    allowed = ["GetHealthStatus"];
    renderPage("/nats/web-01");
    expect(
      await screen.findByText("No NATS on web-01 reports now"),
    ).toBeTruthy();
  });

  test("Timeline has the changes of the controller from the API, in words", async () => {
    faking = true;
    allowed = ["GetHealthStatus", "GetTimeline", "GetAuditLogs"];
    getTimeline.mockClear();
    renderPage("/controller/hub");
    fireEvent.click(await screen.findByRole("tab", { name: "Timeline" }));
    const lines = await waitFor(() => {
      const got = screen.getAllByRole("listitem").map((l) => l.textContent);
      expect(got).toHaveLength(2);
      return got;
    });
    expect(lines[0]).toContain("Made a certificate api");
    expect(lines[0]).toContain("by system controller");
    expect(lines[1]).toContain("Started the rotation of the key");
    expect(lines[1]).toContain("by user alice@example.com");
    expect(getTimeline.mock.calls[0][0]).toEqual({ component: "controller" });
  });

  test("Timeline of NATS has the changes of NATS", async () => {
    faking = true;
    allowed = ["GetHealthStatus", "GetTimeline", "GetAuditLogs"];
    renderPage("/nats/hub");
    fireEvent.click(await screen.findByRole("tab", { name: "Timeline" }));
    const lines = await waitFor(() => {
      const got = screen.getAllByRole("listitem").map((l) => l.textContent);
      expect(got).toHaveLength(1);
      return got;
    });
    expect(lines[0]).toContain("Switched a certificate nats");
  });

  test("a role that may not read the audit log has no Changes", async () => {
    faking = true;
    allowed = ["GetHealthStatus", "GetHealthTimeline", "GetTimeline"];
    renderPage("/controller/hub");
    fireEvent.click(await screen.findByRole("tab", { name: "Timeline" }));
    expect(await screen.findByText("Events")).toBeTruthy();
    expect(screen.queryByText("Changes")).toBeNull();
  });

  test("Timeline is the timeline of the controller, from the API", async () => {
    faking = true;
    allowed = ["GetHealthStatus", "GetHealthTimeline"];
    getHealthTimeline.mockClear();
    renderPage("/controller/hub");
    fireEvent.click(await screen.findByRole("tab", { name: "Timeline" }));
    const lines = await waitFor(() => {
      const got = screen.getAllByRole("listitem").map((l) => l.textContent);
      expect(got).toHaveLength(2);
      return got;
    });
    expect(lines[0]).toContain("Lease taken");
    expect(lines[0]).toContain("hostname");
    expect(lines[1]).toContain("Started version v1.4.0");
    expect(getHealthTimeline.mock.calls[0][0]).toEqual({
      component: "controller",
      host: "hub",
    });
  });

  test("Timeline of NATS is the timeline of NATS", async () => {
    faking = true;
    allowed = ["GetHealthStatus", "GetHealthTimeline"];
    renderPage("/nats/hub");
    fireEvent.click(await screen.findByRole("tab", { name: "Timeline" }));
    const lines = await waitFor(() => {
      const got = screen.getAllByRole("listitem").map((l) => l.textContent);
      expect(got).toHaveLength(1);
      return got;
    });
    expect(lines[0]).toContain("Cert rotated");
    expect(lines[0]).toContain("previous=ab12 current=cd34");
  });

  test("a role that may not read the timeline has no Timeline", async () => {
    faking = true;
    allowed = ["GetHealthStatus"];
    renderPage("/nats/hub");
    await screen.findByRole("tab", { name: "Overview" });
    expect(screen.queryByRole("tab", { name: "Timeline" })).toBeNull();
  });

  test("Timeline has the events and the changes of the controller, each in its list", async () => {
    faking = true;
    allowed = [
      "GetHealthStatus",
      "GetHealthTimeline",
      "GetTimeline",
      "GetAuditLogs",
    ];
    renderPage("/controller/hub");
    fireEvent.click(await screen.findByRole("tab", { name: "Timeline" }));
    const lists = await waitFor(() => {
      const got = screen
        .getAllByRole("list")
        .map((l) => [...l.querySelectorAll("li")].map((i) => i.textContent));
      expect(got).toHaveLength(2);
      return got;
    });
    expect(screen.getByText("Events")).toBeTruthy();
    expect(screen.getByText("Changes")).toBeTruthy();
    expect(lists[0][0]).toContain("Lease taken");
    expect(lists[1][1]).toContain("Started the rotation of the key");
  });
});
