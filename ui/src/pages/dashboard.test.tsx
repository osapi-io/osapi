import { afterAll, beforeEach, describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { MemoryRouter } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import {
  AgentState,
  Expiry,
  type FIPSStats,
  type AgentInfo,
  type Attention,
  type PKICert,
  type PKISoonestCert,
  type StatusResponse,
} from "@/sdk/gen/schemas";
import type { ReconcilerCounts } from "@/hooks/use-reconciler-counts";
import { WithCatalog } from "@/test/with-catalog";

const base: StatusResponse = {
  status: "ok",
  version: "v0.3.1-0.20261221025352-abcdef123456",
  uptime: "1h20m16s",
  consumers: 0,
  checks: [{ name: "nats", status: "ok" }],
  registry: [
    {
      type: "controller",
      hostname: "controller-1",
      status: "ok",
      parts: "1/1",
      fips: "off · 1 TLS listener not approved",
      fips_mode: "off",
      fips_approved: false,
      nats: {
        url: "tls://nats.example.com:4222",
        server_name: "nats-1",
        addr: "192.0.2.10:4222",
      },
      components: [
        {
          type: "api",
          status: "ok",
          address: "0.0.0.0:8080",
          fips_approved: null,
        },
      ],
    },
  ],
  agents: { ready: 2, total: 2, admitted: 2, tone: "ok" },
  jobs: {
    total: 3,
    submitted: 0,
    processing: 0,
    completed: 3,
    failed: 0,
    not_found: 0,
    dlq: 0,
  },
};

let health: StatusResponse;
let healthError: string | null;
const refreshHealth = mock(async () => {});
let agents: AgentInfo[];
let certs: PKICert[];
let soonest: PKISoonestCert | undefined;
let admissions: number | null;
let approvals: number | null;
let reconcilers: ReconcilerCounts | null;

// bun keeps a module mock for the whole run, so each fake hook calls the
// real one outside the tests of this file: the side bar and the Agents page
// use the same hooks.
let faking = false;
async function fake(path: string, name: string, hook: () => unknown) {
  const real = await import(path);
  const realHook = real[name] as (...args: unknown[]) => unknown;
  void mock.module(path, () => ({
    ...real,
    [name]: (...args: unknown[]) => (faking ? hook() : realHook(...args)),
  }));
}
await fake("@/hooks/use-vim-scroll", "useVimScroll", () => {});
await fake("@/hooks/use-health", "useHealth", () => ({
  data: health,
  error: healthError,
  loading: false,
  refresh: refreshHealth,
}));
await fake("@/hooks/use-agents", "useAgents", () => ({
  agents,
  error: null,
  loading: false,
  refresh: () => {},
}));
await fake("@/hooks/use-certs", "useCerts", () => ({
  certs,
  soonest,
  error: null,
}));
await fake("@/hooks/use-tls", "useTLS", () => ({
  sections: [],
  find: () => undefined,
  error: null,
}));
await fake(
  "@/hooks/use-pending-admissions",
  "usePendingAdmissions",
  () => admissions,
);
await fake(
  "@/hooks/use-pending-approvals",
  "usePendingApprovals",
  () => approvals,
);
await fake(
  "@/hooks/use-reconciler-counts",
  "useReconcilerCounts",
  () => reconcilers,
);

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

const show = () => render(<Dashboard />, { wrapper: Wrapper });

const cert = (days: number, expiry: Expiry): PKICert => ({
  component: "controller",
  hostname: "hub",
  name: "api",
  file: "/etc/osapi/api.crt",
  source: "self-signed",
  state: "ok",
  days_left: days,
  fips_approved: null,
  expiry,
});

/** The tile whose label is label, as its link, or null. */
const tile = (label: string) =>
  screen.queryByText(label, { selector: "p" })?.closest("a") ?? null;

/** The rows of the Health box, as their text and their link. */
const healthRows = () =>
  [
    ...screen
      .getByRole("heading", { name: "Health" })
      .parentElement!.querySelectorAll(":scope > div > a"),
  ].map((r) => [r.textContent, r.getAttribute("href")]);

describe("Dashboard", () => {
  beforeEach(() => {
    faking = true;
    health = base;
    healthError = null;
    agents = [];
    certs = [];
    soonest = undefined;
    admissions = null;
    approvals = null;
    reconcilers = null;
    allowed = [];
  });
  afterAll(() => {
    faking = false;
  });

  test("a failed poll keeps the last data under the error, with a retry", () => {
    healthError = "Failed to fetch health";
    show();
    expect(screen.getByRole("alert").textContent).toContain(healthError);
    expect(screen.getAllByText("Controller").length).toBeGreaterThan(0);
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(refreshHealth).toHaveBeenCalledTimes(1);
  });

  test.each<[string, string, string]>([
    ["Pending admission", "/admission?status=pending", "text-status-pending"],
    ["Pending approval", "/extensions?view=approvals", "text-status-pending"],
    ["Failed jobs", "/jobs?status=failed", "text-status-error"],
    ["Dead letters", "/jobs?view=deadletters", "text-status-error"],
  ])("Needs you: the %s tile is one link, to %s", (label, href, color) => {
    allowed = ["GetJobs", "ListDeadLetters"];
    admissions = 1;
    approvals = 2;
    health = { ...base, jobs: { ...base.jobs!, failed: 2, dlq: 3 } };
    show();
    expect(tile(label)?.getAttribute("href")).toBe(href);
    expect(tile(label)!.querySelectorAll("a").length).toBe(0);
    expect(tile(label)!.querySelectorAll("p")[1].className).toContain(color);
  });

  test("Needs you: a role that cannot list the approvals has no tile of them", () => {
    admissions = 1;
    show();
    expect(tile("Pending admission")).toBeTruthy();
    expect(tile("Pending approval")).toBeNull();
  });

  test("Needs you is not drawn while each count is 0: the title line is the all-clear", () => {
    allowed = ["GetJobs", "ListDeadLetters"];
    admissions = 0;
    approvals = 0;
    show();
    expect(screen.queryByText("Needs you")).toBeNull();
    expect(screen.queryByText("Nothing needs you")).toBeNull();
    expect(screen.getByText("Nothing needs attention")).toBeTruthy();
  });

  test("Health has one row for each part, each a link, the ones that are not fine first", () => {
    allowed = ["GetAgents", "ListPKICerts", "ListPKITLS"];
    // A host that stopped reporting is not in total, and stays in admitted.
    health = {
      ...base,
      agents: { ready: 5, total: 5, admitted: 6, tone: "warn" },
      fips: { approved: 0, total: 1, tone: "warn" },
      certificates: { tone: "ok" },
    };
    reconcilers = { total: 25, healthy: 25, errors: 0, paused: 0, trouble: [] };
    certs = [cert(89, Expiry.ok)];
    soonest = {
      hostname: "hub",
      name: "api",
      days_left: 89,
      expiry: Expiry.ok,
    };
    show();
    // The rows whose tone is amber move up.
    expect(healthRows()).toEqual([
      ["Agents5/6 Ready", "/agents"],
      ["FIPS0/1 processes approved in FIPS mode", "/crypto"],
      [
        "Controllercontroller-11/1 parts· age 1h 20m· v0.3.1· FIPS off",
        "/controller/controller-1",
      ],
      ["Reconcilers25/25 healthy", "/reconcilers"],
      ["Certificatesfirst expires in 89 days", "/certificates"],
    ]);
    expect(screen.getAllByText("v0.3.1")[0].getAttribute("title")).toBe(
      base.version!,
    );
  });

  test("the Controller row has who built its binary and its extensions, from the API", () => {
    health = {
      ...base,
      registry: [
        {
          ...base.registry![0],
          build: "built by this fleet, key 2",
          extensions: [
            {
              name: "acme.backup",
              kind: "endpoint",
              module: "github.com/acme/osapi-backup",
              module_version: "v0.5.0",
            },
            {
              name: "acme.disk",
              kind: "behavior",
              module: "github.com/acme/osapi-disk",
              module_version: "v0.1.0",
            },
          ],
        },
      ],
    };
    show();
    expect(healthRows()).toContainEqual([
      "Controllercontroller-11/1 parts· age 1h 20m· v0.3.1· built by this fleet, key 2· FIPS off· extensions acme.backup, acme.disk",
      "/controller/controller-1",
    ]);
  });

  test("the Certificates row says one expired from the expiry of the API", () => {
    allowed = ["ListPKICerts"];
    // Less than a day after it expired, days_left is 0.
    certs = [cert(0, Expiry.expired)];
    soonest = {
      hostname: "hub",
      name: "api",
      days_left: 0,
      expiry: Expiry.expired,
    };
    show();
    const row = screen.getByRole("link", { name: /^Certificates/ });
    expect(row.textContent).toBe("Certificatesone expired");
  });

  test.each<[FIPSStats, string, string]>([
    [{ approved: 1, total: 1, tone: "ok" }, "1/1", "bg-primary"],
    [{ approved: 0, total: 1, tone: "warn" }, "0/1", "bg-status-pending"],
  ])(
    "the FIPS row has the counts and the tone of the API: %o",
    (fips, count, dot) => {
      allowed = ["ListPKITLS"];
      health = { ...base, fips };
      show();
      const row = screen.getByRole("link", { name: /^FIPS/ });
      expect(row.textContent).toBe(
        `FIPS${count} processes approved in FIPS mode`,
      );
      expect(row.querySelector("span")!.className).toContain(dot);
    },
  );

  test("no FIPS row without the pki read of the Crypto page", () => {
    allowed = ["GetHealthStatus"];
    health = { ...base, fips: { approved: 1, total: 1, tone: "ok" } };
    show();
    expect(screen.queryByRole("link", { name: /^FIPS/ })).toBeNull();
  });

  test("the Controller card shows each part with its status, address and link", () => {
    health = {
      ...base,
      checks: [{ name: "reconcilers", status: "error", error: "1: hostname" }],
    };
    allowed = ["GetReconcilers"];
    show();
    expect(screen.getByText("0.0.0.0:8080")).toBeTruthy();
    expect(screen.getByText("nats-1 · 192.0.2.10:4222")).toBeTruthy();
    expect(screen.getByText("error").className).toContain("text-status-error");
    expect(screen.getByTitle("1: hostname").className).toContain(
      "text-status-error",
    );
    expect(
      screen.getByRole("link", { name: "reconcilers" }).getAttribute("href"),
    ).toBe("/reconcilers");
  });

  test("Show details adds the storage and the full versions", () => {
    health = {
      ...base,
      kv_buckets: [
        { name: "agent-registry", keys: 2, bytes: 10, max_bytes: 0 },
      ],
    };
    show();
    expect(screen.queryByText("agent-registry", { exact: false })).toBeNull();
    const toggle = screen.getByRole("button", { name: "Show details" });
    expect(toggle.getAttribute("aria-expanded")).toBe("false");
    fireEvent.click(toggle);
    expect(toggle.getAttribute("aria-expanded")).toBe("true");
    expect(screen.getByText("agent-registry", { exact: false })).toBeTruthy();
    expect(screen.getAllByText(base.version!).length).toBeGreaterThan(0);
  });

  test.each<[string, Attention, string]>([
    [
      "a check of reconcilers",
      {
        tone: "warn",
        kind: "check",
        name: "reconcilers",
        text: "reconcilers: 1 is paused: keycache",
      },
      "/reconcilers",
    ],
    [
      "another check",
      { tone: "err", kind: "check", name: "kv", text: "kv: no bucket" },
      "/controller/controller-1",
    ],
    [
      "a certificate",
      {
        tone: "err",
        kind: "cert",
        hostname: "hub",
        name: "api",
        text: "Certificate api on hub expires in 5 days",
      },
      "/certificates/hub/api",
    ],
    [
      "the controller",
      {
        tone: "err",
        kind: "controller",
        hostname: "controller-1",
        name: "api",
        text: "api on controller-1 is error",
      },
      "/controller/controller-1",
    ],
    [
      "a NATS server",
      { tone: "warn", kind: "nats", hostname: "hub", text: "hub is stale" },
      "/nats/hub",
    ],
    [
      "an agent",
      {
        tone: "warn",
        kind: "agent",
        hostname: "web-02",
        text: "web-02 is Draining",
      },
      "/agents/web-02",
    ],
  ])(
    "Needs attention has the line of the API of %s, with its link",
    (_, line, href) => {
      health = { ...base, attention: [line] };
      show();
      expect(screen.getByText("1 thing needs attention")).toBeTruthy();
      const lines = screen
        .getAllByRole("link")
        .map((a) => [a.textContent, a.getAttribute("href")]);
      expect(lines).toContainEqual([`${line.text}Open`, href]);
    },
  );

  test.each<[string, Attention, string]>([
    [
      "Controller",
      { tone: "err", kind: "check", name: "kv", text: "kv: no bucket" },
      "bg-status-error",
    ],
    [
      "Reconcilers",
      {
        tone: "warn",
        kind: "check",
        name: "reconcilers",
        text: "reconcilers: 1 is paused: keycache",
      },
      "bg-status-pending",
    ],
  ])(
    "the Health row %s has the tone of the worst line of the API",
    (name, line, dot) => {
      allowed = ["GetAgents", "ListPKICerts"];
      health = { ...base, attention: [line] };
      reconcilers = { total: 2, healthy: 2, errors: 0, paused: 0, trouble: [] };
      certs = [cert(89, Expiry.ok)];
      show();
      const row = screen
        .getAllByRole("link")
        .find((a) => a.querySelector("b")?.textContent === name)!;
      expect(row.querySelector("span")!.className).toContain(dot);
    },
  );

  test.each<[string, Partial<StatusResponse>, string]>([
    [
      "Agents",
      { agents: { ready: 2, total: 2, admitted: 2, tone: "warn" } },
      "bg-status-pending",
    ],
    ["Certificates", { certificates: { tone: "err" } }, "bg-status-error"],
    [
      "FIPS",
      { fips: { approved: 1, total: 2, tone: "warn" } },
      "bg-status-pending",
    ],
  ])("the Health row %s has the tone of the API", (name, part, dot) => {
    allowed = ["GetAgents", "ListPKICerts", "ListPKITLS"];
    health = { ...base, ...part };
    certs = [cert(89, Expiry.ok)];
    show();
    const row = screen
      .getAllByRole("link")
      .find((a) => a.querySelector("b")?.textContent === name)!;
    expect(row.querySelector("span")!.className).toContain(dot);
  });

  test("the Health rows and the cards of the controller and NATS link to their pages", () => {
    health = {
      ...base,
      registry: [
        ...base.registry!,
        {
          type: "nats",
          hostname: "hub",
          status: "ok",
          fips_approved: null,
          components: [{ type: "server", status: "ok", fips_approved: null }],
        },
      ],
    };
    show();
    const hrefs = screen
      .getAllByRole("link")
      .map((l) => l.getAttribute("href") ?? "")
      .filter((h) => /^\/(controller|nats)\//.test(h));
    expect(hrefs.sort()).toEqual([
      "/controller/controller-1",
      "/controller/controller-1",
      "/nats/hub",
      "/nats/hub",
    ]);
  });

  test("the agents are the original cards, each of them", () => {
    allowed = ["GetAgents"];
    agents = Array.from({ length: 10 }, (_, i) => ({
      hostname: `web-${String(i).padStart(2, "0")}`,
      state: AgentState.Ready,
      fips_approved: null,
      pending_changes: null,
      key_stored: false,
      verified: false,
    }));
    show();
    expect(screen.getAllByRole("link", { name: /^web-\d\d$/ }).length).toBe(10);
    expect(screen.getByText("Agents (10)")).toBeTruthy();
  });
});
