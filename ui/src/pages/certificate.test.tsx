import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { WithCatalog } from "@/test/with-catalog";

const cert = (component: string, hostname: string, name: string) => ({
  component,
  hostname,
  name,
  file: `/etc/osapi/${name}.crt`,
  source: "self-signed",
  state: "ok",
  days_left: 89,
  expiry: "ok",
  expires: "2027-03-20T00:00:00Z",
  not_before: "2026-12-20T00:00:00Z",
  subject: `CN=${hostname}`,
  issuer: `CN=${hostname}`,
  fingerprint: "ab12cd34",
  key: "ECDSA P-256",
});

const pkiPath = "@/sdk/gen/pki-api-pki-operations/pki-api-pki-operations";
const realPki = await import(pkiPath);
void mock.module(pkiPath, () => ({
  ...realPki,
  // pki cert get, which osapi client pki cert get calls: the page reads
  // the one certificate, not the list.
  getPKICert: async (name: string, params?: { hostname?: string }) => {
    const c = [
      cert("controller", "hub", "api"),
      cert("nats", "hub", "nats"),
      cert("agent", "web-01", "agent-metrics"),
    ].find((x) => x.name === name && x.hostname === params?.hostname);
    return c
      ? { status: 200, data: c }
      : {
          status: 404,
          data: {
            error: `host "${params?.hostname}" has no certificate "${name}"`,
          },
        };
  },
}));

// The timeline of each certificate, as the API merges it.
const timelines: Record<string, unknown[]> = {
  api: [
    {
      time: "2026-12-20T10:00:00Z",
      kind: "audit",
      reason: "cert.create",
      message: "Made a certificate api",
      object: "1",
      actor: { kind: "system", name: "controller" },
    },
  ],
  nats: [
    {
      time: "2026-12-20T11:00:00Z",
      kind: "audit",
      reason: "cert.switch",
      message: "Switched a certificate nats",
      object: "2",
      actor: { kind: "system", name: "nats" },
    },
    {
      time: "2026-12-20T09:00:00Z",
      kind: "audit",
      reason: "ok",
      message: "Started the rotation of the certificate",
      object: "3",
      actor: { kind: "user", name: "alice" },
    },
  ],
};

const timelinePath = "@/sdk/gen/timeline-api-timeline/timeline-api-timeline";
const realTimeline = await import(timelinePath);
const timelineCalls: unknown[] = [];
void mock.module(timelinePath, () => ({
  ...realTimeline,
  getTimeline: async (params: { certificate: string }) => {
    timelineCalls.push(params);
    return {
      status: 200,
      data: { items: timelines[params.certificate] ?? [] },
    };
  },
}));

const { CertificatePage } = await import("@/pages/certificate");

const auth = {
  canCall: (op: string) => ["GetPKICert", "GetTimeline"].includes(op),
} as unknown as AuthState;

function show(path: string) {
  render(
    <MemoryRouter initialEntries={[path]}>
      <AuthContext.Provider value={auth}>
        <WithCatalog>
          <Routes>
            <Route
              path="/certificates/:host/:name"
              element={<CertificatePage />}
            />
          </Routes>
        </WithCatalog>
      </AuthContext.Provider>
    </MemoryRouter>,
  );
}

describe("CertificatePage", () => {
  test("the fields of the certificate, with its host and its component", async () => {
    show("/certificates/hub/api");
    // The status is the expiry of the API.
    expect(await screen.findByText("Ok")).toBeTruthy();
    expect(screen.getByRole("heading", { name: "api" })).toBeTruthy();
    expect(screen.getAllByText("CN=hub").length).toBe(2);
    expect(screen.getByText("ab12cd34")).toBeTruthy();
    expect(screen.getByText("self-signed")).toBeTruthy();
    expect(screen.getByRole("link", { name: "hub" }).getAttribute("href")).toBe(
      "/agents/hub",
    );
    expect(
      screen.getByRole("link", { name: "controller" }).getAttribute("href"),
    ).toBe("/controller/hub");
  });

  test("Timeline is the timeline of this certificate from the API", async () => {
    timelineCalls.length = 0;
    show("/certificates/hub/api");
    fireEvent.click(await screen.findByRole("tab", { name: /^Timeline/ }));
    expect(await screen.findByText("Made a certificate api")).toBeTruthy();
    expect(screen.getByText("by system controller")).toBeTruthy();
    expect(screen.queryByText(/Switched/)).toBeNull();
    expect(timelineCalls[0]).toEqual({ certificate: "api" });
  });

  test("the certificate of NATS has its switch and the rotations that people asked", async () => {
    show("/certificates/hub/nats");
    fireEvent.click(await screen.findByRole("tab", { name: /^Timeline/ }));
    expect(await screen.findByText("Switched a certificate nats")).toBeTruthy();
    expect(
      screen.getByText("Started the rotation of the certificate"),
    ).toBeTruthy();
    expect(screen.getByText("by user alice")).toBeTruthy();
  });

  test("a certificate that the host does not have is the error of the API", async () => {
    show("/certificates/web-01/api");
    expect(
      await screen.findByText('host "web-01" has no certificate "api"'),
    ).toBeTruthy();
  });

  test("an agent host keeps no audit log, and the page says so", async () => {
    show("/certificates/web-01/agent-metrics");
    fireEvent.click(await screen.findByRole("tab", { name: /^Timeline/ }));
    expect(screen.getByText(/An agent host keeps no audit log/)).toBeTruthy();
  });
});
