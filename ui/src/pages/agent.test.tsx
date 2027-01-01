import { beforeEach, describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { AgentState, type AgentInfo } from "@/sdk/gen/schemas";
import { CatalogContext } from "@/lib/catalog-context";
import { buildIndex, type CatalogIndex } from "@/lib/catalog-index";
import { testCatalog, testIndex } from "@/test/catalog";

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
  // The API answers the certificates of the host that the call names, and
  // the one of them that expires first.
  listPKICerts: async (params?: { hostname?: string }) => ({
    status: 200,
    data:
      params?.hostname === "web-01"
        ? {
            items: [],
            soonest: {
              hostname: "web-01",
              name: "agent",
              days_left: 12,
              expiry: "soon",
            },
          }
        : {
            items: [],
            soonest: {
              hostname: "web-02",
              name: "agent",
              days_left: 3,
              expiry: "soon",
            },
          },
  }),
}));

const timelinePath = "@/sdk/gen/timeline-api-timeline/timeline-api-timeline";
const realTimeline = await import(timelinePath);
const timelineCalls: unknown[] = [];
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
          {
            time: "2026-12-20T09:00:00Z",
            kind: "agent",
            host: "web-01",
            reason: "started",
            message: "started",
            object: "0123456789abcdef",
            actor: { kind: "agent", name: "web-01" },
          },
        ],
      },
    };
  },
}));

const { AgentPage } = await import("@/pages/agent");

let allowed: string[] = [];
const auth = {
  canCall: (operation: string) => allowed.includes(operation),
} as unknown as AuthState;

function show(catalog: CatalogIndex = testIndex) {
  return render(
    <MemoryRouter initialEntries={["/agents/web-01"]}>
      <AuthContext.Provider value={auth}>
        <CatalogContext.Provider value={catalog}>
          <Routes>
            <Route path="/agents/:hostname" element={<AgentPage />} />
          </Routes>
        </CatalogContext.Provider>
      </AuthContext.Provider>
    </MemoryRouter>,
  );
}

// factRow is the key, the type and the value of the row of the fact key.
const factRow = (key: string) =>
  within(screen.getByText(key).closest("tr")!)
    .getAllByRole("cell")
    .map((c) => c.textContent);

const base: AgentInfo = {
  hostname: "web-01",
  state: AgentState.Ready,
  fips_approved: null,
  pending_changes: null,
  key_stored: false,
  verified: false,
  machine_id: "0123456789abcdef",
  labels: { distro: "ubuntu" },
  label_owners: { distro: "file" },
  reported_labels: { env: "dev" },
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
      "the fields, with the labels and the reported labels as chips, the keys and the TLS listeners",
      () => {
        expect(screen.getByText("0123456789abcdef")).toBeTruthy();
        expect(screen.getByText("distro:ubuntu").className).toContain("border");
        // The owner of the label comes from the API.
        expect(
          screen.getByText("Labels:").nextElementSibling!.textContent,
        ).toBe("distro:ubuntu · file");
        expect(
          screen.getByText("Reported labels:").nextElementSibling!.textContent,
        ).toBe("env:dev");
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
  test("the overview has the age of the agent and the uptime of the system", async () => {
    agent = {
      ...base,
      started_at: new Date(Date.now() - 2 * 3600 * 1000).toISOString(),
      uptime: "1 day, 2 hours, 5 minutes",
    };
    allowed = ["GetAgentDetails"];
    show();
    await loaded();
    expect(screen.getByText("Age:")).toBeTruthy();
    expect(screen.getByText("Uptime:")).toBeTruthy();
    expect(screen.getByText("1 day, 2 hours, 5 minutes")).toBeTruthy();
    expect(screen.queryByText("Up:")).toBeNull();
  });
  test("the version has who built the binary beside it, and gohai has its version", async () => {
    agent = {
      ...base,
      version: "v1.4.0",
      build: "built by this fleet, key 2",
      gohai_version: "v1.33.0",
    };
    show();
    await loaded();
    expect(screen.getByText("v1.4.0", { exact: false }).textContent).toBe(
      "v1.4.0 · built by this fleet, key 2",
    );
    expect(screen.getByText("v1.33.0")).toBeTruthy();
  });

  test("the extensions of the host are one table, with the count and the flag of the API", async () => {
    agent = {
      ...base,
      extension_count: "2 differs",
      extensions_differ: true,
      extensions: [
        {
          name: "acme.raid",
          kind: "collector",
          module: "github.com/acme/gohai-raid",
          module_version: "v1.2.0",
          sum_status: "verified",
        },
        {
          name: "acme.backup",
          kind: "behavior",
          module: "github.com/acme/osapi-backup",
          module_version: "v0.4.0",
          sum_status: "private",
          differs: "the controller has v0.5.0",
        },
      ],
    };
    show();
    await loaded();
    expect(screen.getByText("2 differs").className).toContain(
      "text-status-pending",
    );
    expect(screen.getByText("acme.raid").closest("tr")!.textContent).toContain(
      "collector",
    );
    expect(screen.getByText("the controller has v0.5.0")).toBeTruthy();
  });

  test("the fact of a gohai extension with fields in the catalog has each field with its type", async () => {
    agent = {
      ...base,
      facts: { "acme.raid": { disks: 2, members: ["sda", "sdb"], spare: 1 } },
    };
    show(
      buildIndex({
        ...testCatalog,
        collectors: [
          {
            name: "acme.raid",
            fields: [
              { name: "disks", type: "int" },
              { name: "members", type: "[]string" },
            ],
          },
        ],
      }),
    );
    await loaded();
    expect(factRow("acme.raid.disks")).toEqual(["acme.raid.disks", "int", "2"]);
    expect(factRow("acme.raid.members")).toEqual([
      "acme.raid.members",
      "[]string",
      "0: sda\n1: sdb",
    ]);
    // A key that the catalog does not name still shows, as its text.
    expect(factRow("acme.raid.spare")).toEqual(["acme.raid.spare", "-", "1"]);
  });

  test("the fact of a gohai extension with no fields in the catalog is one line for each dotted key", async () => {
    agent = {
      ...base,
      facts: { "acme.raid": { disks: 2, members: ["sda"] } },
    };
    show();
    await loaded();
    expect(factRow("acme.raid.disks")).toEqual(["acme.raid.disks", "-", "2"]);
    expect(factRow("acme.raid.members.0")).toEqual([
      "acme.raid.members.0",
      "-",
      "sda",
    ]);
  });

  test("the limits of the host have each directive, no_effect in amber, the use and the pressure", async () => {
    agent = {
      ...base,
      limits: {
        applies: true,
        cgroup_version: "v2",
        systemd_version: 255,
        directives: [
          {
            component: "nats",
            unit: "osapi-nats.service",
            directive: "IOWeight",
            set: "200",
            read: "200",
            no_effect:
              "vda has the scheduler mq-deadline: IOWeight needs BFQ or io.cost",
          },
          {
            component: "agent",
            unit: "osapi-agent.service",
            directive: "MemoryHigh",
            set: "512M",
            read: "536870912",
          },
        ],
        slice: {
          name: "osapi.slice",
          memory_current: 1024,
          memory_peak: null,
          tasks: null,
          cpu_seconds: null,
          io_read_bytes: 0,
          io_write_bytes: 2048,
        },
        pressure: [
          {
            resource: "memory",
            some_avg10: 0.5,
            some_avg60: 0.25,
            full_avg60: null,
          },
        ],
      },
    };
    show();
    await loaded();
    expect(screen.getByText("Limits")).toBeTruthy();
    expect(screen.getByText("v2")).toBeTruthy();
    const marked = screen.getByText(
      "vda has the scheduler mq-deadline: IOWeight needs BFQ or io.cost",
    );
    expect(marked.className).toContain("text-status-pending");
    expect(screen.getByText("osapi.slice")).toBeTruthy();
    expect(screen.getByText("0.25")).toBeTruthy();
    // A value that the host does not give is null, and has no pair.
    expect(screen.queryByText("Memory peak:")).toBeNull();
  });

  test("a host where the limits do not apply has the reason, not a table", async () => {
    agent = {
      ...base,
      limits: {
        applies: false,
        reason: "the host has no cgroups: its service manager is launchd",
      },
    };
    show();
    await loaded();
    expect(
      screen.getByText(
        "the host has no cgroups: its service manager is launchd",
      ),
    ).toBeTruthy();
    expect(screen.queryByText("No effect")).toBeNull();
  });

  test("a systemd host with no cgroup facts has the reason and the directives", async () => {
    agent = {
      ...base,
      limits: {
        applies: true,
        reason:
          "the agent reports no cgroup facts: agent.facts.disabled can leave out cgroup",
        directives: [
          {
            component: "agent",
            unit: "osapi-agent.service",
            directive: "TasksMax",
            set: "512",
            read: "512",
          },
        ],
      },
    };
    show();
    await loaded();
    expect(
      screen.getByText(
        "the agent reports no cgroup facts: agent.facts.disabled can leave out cgroup",
      ),
    ).toBeTruthy();
    expect(screen.getByText("TasksMax")).toBeTruthy();
  });

  test("a host with no extension has no table of them", async () => {
    show();
    await loaded();
    expect(screen.queryByText("Extensions")).toBeNull();
  });

  test("the overview has the FIPS mode and the first certificate to expire", async () => {
    agent = {
      ...base,
      fips: "off · 1 TLS listener not approved",
      fips_mode: "off",
      fips_approved: false,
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
  test("Timeline is the timeline of the agent from the API", async () => {
    allowed = ["GetAgentDetails", "GetTimeline"];
    timelineCalls.length = 0;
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
    expect(screen.getByText("by user alice")).toBeTruthy();
    expect(screen.getByText("Started")).toBeTruthy();
    expect(timelineCalls).toEqual([{ agent: "web-01" }]);
  });
});
