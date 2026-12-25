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
  listPKICerts: async () => ({
    status: 200,
    data: {
      items: [
        cert("controller", "hub", "api"),
        cert("nats", "hub", "nats"),
        cert("agent", "web-01", "agent-metrics"),
      ],
    },
  }),
}));

const entry = (
  id: string,
  at: string,
  fields: Record<string, unknown>,
): Record<string, unknown> => ({
  id,
  timestamp: at,
  method: "",
  path: "",
  response_code: 200,
  source_ip: "",
  duration_ms: 0,
  roles: [],
  ...fields,
});

// The writes of the certificates, newest first: 20 of the metrics
// certificate are newer than each change of api and nats.
const certLog = [
  ...Array.from({ length: 20 }, (_, i) =>
    entry(`m${i}`, `2026-12-21T10:${String(59 - i).padStart(2, "0")}:00Z`, {
      actor: "system",
      user: "controller",
      action: "cert.rotate",
      operation_id: "cert.rotate",
      what: "Rotated a certificate",
      target: "controller-metrics",
    }),
  ),
  entry("2", "2026-12-20T11:00:00Z", {
    actor: "system",
    user: "nats",
    action: "cert.switch",
    operation_id: "cert.switch",
    what: "Switched a certificate",
    target: "nats",
    request_summary: "reason=trusted",
  }),
  entry("1", "2026-12-20T10:00:00Z", {
    actor: "system",
    user: "controller",
    action: "cert.create",
    operation_id: "cert.create",
    what: "Made a certificate",
    target: "api",
    request_summary: "file=/etc/osapi/api.crt",
  }),
];

const auditPath = "@/sdk/gen/audit-log-api-audit/audit-log-api-audit";
const realAudit = await import(auditPath);
// The API filters by the target, then gives the newest limit entries.
void mock.module(auditPath, () => ({
  ...realAudit,
  getAuditLogs: async (params: {
    operation?: string;
    target?: string;
    limit?: number;
  }) => ({
    status: 200,
    data: {
      items:
        params.operation === "cert."
          ? certLog
              .filter((e) => !params.target || e.target === params.target)
              .slice(0, params.limit)
          : [
              entry("3", "2026-12-20T09:00:00Z", {
                user: "alice",
                method: "POST",
                path: "/api/pki/nats",
                operation_id: "RotatePKINATSCert",
                response_code: 202,
              }),
            ],
      total_items: 1,
    },
  }),
}));

const { CertificatePage } = await import("@/pages/certificate");

const auth = {
  canCall: (op: string) => ["ListPKICerts", "GetAuditLogs"].includes(op),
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
    expect(await screen.findByText("Valid")).toBeTruthy();
    expect(screen.getByRole("heading", { name: "api" })).toBeTruthy();
    expect(screen.getAllByText("CN=hub").length).toBe(2);
    expect(screen.getByText("ab12cd34")).toBeTruthy();
    expect(screen.getByText("self-signed")).toBeTruthy();
    expect(screen.getByRole("link", { name: "hub" }).getAttribute("href")).toBe(
      "/agents/hub",
    );
    expect(
      screen.getByRole("link", { name: "controller" }).getAttribute("href"),
    ).toBe("/#controller");
  });

  test("Timeline has the changes of this certificate only, also older ones", async () => {
    show("/certificates/hub/api");
    fireEvent.click(await screen.findByRole("tab", { name: /^Timeline/ }));
    expect(
      await screen.findByText("Made a certificate: file=/etc/osapi/api.crt"),
    ).toBeTruthy();
    expect(screen.queryByText(/Switched/)).toBeNull();
    expect(screen.queryByText(/Rotated/)).toBeNull();
    expect(screen.queryByText(/Rotate p k i/i)).toBeNull();
  });

  test("the certificate of NATS has its switch and the rotations that people asked", async () => {
    show("/certificates/hub/nats");
    fireEvent.click(await screen.findByRole("tab", { name: /^Timeline/ }));
    expect(
      await screen.findByText("Switched a certificate: reason=trusted"),
    ).toBeTruthy();
    expect(screen.getByText("by user alice")).toBeTruthy();
  });

  test("an agent host keeps no audit log, and the page says so", async () => {
    show("/certificates/web-01/agent-metrics");
    fireEvent.click(await screen.findByRole("tab", { name: /^Timeline/ }));
    expect(screen.getByText(/An agent host keeps no audit log/)).toBeTruthy();
  });
});
