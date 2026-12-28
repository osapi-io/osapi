import { describe, expect, mock, test } from "bun:test";
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { WithCatalog } from "@/test/with-catalog";
import type { ReconcilerDetail } from "@/sdk/gen/schemas";

let detail: ReconcilerDetail;
const base: ReconcilerDetail = {
  name: "hostname",
  description: "Renames each machine.",
  kind: "AgentHostname",
  process: "controller",
  mode: "leader",
  leader: "controller-01",
  runs_on: "the controller that holds the lease: controller-01",
  status: "healthy",
  paused: false,
  no_pause: false,
  queue: 0,
  keys: 1,
  results: [
    {
      key: "agents.web-01",
      host: "controller-01",
      outcome: "done",
      retries: 0,
      time: "2026-12-20T10:00:00Z",
    },
  ],
};

const path = "@/sdk/gen/reconciler-api-reconciler/reconciler-api-reconciler";
const real = await import(path);
const pauseReconciler = mock(async () => ({ status: 204, data: undefined }));
const resumeReconciler = mock(async () => ({ status: 204, data: undefined }));
const runReconciler = mock(async () => ({ status: 204, data: undefined }));
void mock.module(path, () => ({
  ...real,
  getReconciler: async () => ({ status: 200, data: detail }),
  pauseReconciler,
  resumeReconciler,
  runReconciler,
}));

// The timeline of the reconciler: each result of a key, also the older
// ones, and a pause of a person.
const timelinePath = "@/sdk/gen/timeline-api-timeline/timeline-api-timeline";
const timelineApi = await import(timelinePath);
const getTimeline = mock(async (_params?: Record<string, unknown>) => ({
  status: 200,
  data: {
    items: [
      {
        time: "2026-12-20T10:02:00Z",
        kind: "audit",
        reason: "ok",
        message: "Paused reconciler hostname",
        object: "a1",
        actor: { kind: "user", name: "alice" },
      },
      {
        time: "2026-12-20T10:00:00Z",
        kind: "reconciler",
        host: "controller-01",
        reason: "done",
        message: "agents.web-01",
        object: "hostname",
        actor: { kind: "reconciler", name: "reconciler:hostname" },
      },
      {
        time: "2026-12-20T09:00:00Z",
        kind: "reconciler",
        host: "controller-01",
        reason: "error",
        message: "agents.web-01: the job timed out",
        object: "hostname",
        actor: { kind: "reconciler", name: "reconciler:hostname" },
      },
    ],
  },
}));
void mock.module(timelinePath, () => ({ ...timelineApi, getTimeline }));

const { ReconcilerPage } = await import("@/pages/reconciler");

let allowed: string[] = [];
const auth = {
  canCall: (op: string) => allowed.includes(op),
} as unknown as AuthState;

function renderPage() {
  render(
    <MemoryRouter initialEntries={["/reconcilers/hostname"]}>
      <AuthContext.Provider value={auth}>
        <WithCatalog>
          <Routes>
            <Route path="/reconcilers/:name" element={<ReconcilerPage />} />
          </Routes>
        </WithCatalog>
      </AuthContext.Provider>
    </MemoryRouter>,
  );
}

const write = [
  "GetReconciler",
  "PauseReconciler",
  "ResumeReconciler",
  "RunReconciler",
];

/** The labeled actions of the page, in their order. */
const actions = () =>
  screen
    .queryAllByRole("button")
    .map((b) => b.textContent)
    .filter((t) => ["Run now", "Pause", "Resume"].includes(t ?? ""));

describe("ReconcilerPage", () => {
  test.each<[string, Partial<ReconcilerDetail>, string[], string[]]>([
    ["admin on a running loop", {}, write, ["Run now", "Pause"]],
    ["admin on a paused loop", { paused: true }, write, ["Resume", "Run now"]],
    ["a loop that does not pause", { no_pause: true }, write, ["Run now"]],
    ["a loop of the agents has no run", { process: "agent" }, write, ["Pause"]],
  ])("the actions: %s", async (_, change, can, want) => {
    detail = { ...base, ...change };
    allowed = can;
    renderPage();
    await screen.findByRole("tab", { name: "Timeline" });
    expect(actions()).toEqual(want);
  });

  test("a role that may only read has no action", async () => {
    detail = base;
    allowed = ["GetReconciler"];
    renderPage();
    await screen.findByRole("tab", { name: "Timeline" });
    expect(actions()).toEqual([]);
  });

  test.each<[string, Partial<ReconcilerDetail>, string, boolean]>([
    ["Pause asks first", {}, "Pause", true],
    ["Run now asks first", {}, "Run now", true],
    ["Resume does not ask", { paused: true }, "Resume", false],
  ])("%s", async (_, change, action, asks) => {
    detail = { ...base, ...change };
    allowed = write;
    pauseReconciler.mockClear();
    resumeReconciler.mockClear();
    runReconciler.mockClear();
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: action }));
    const send =
      action === "Pause"
        ? pauseReconciler
        : action === "Resume"
          ? resumeReconciler
          : runReconciler;
    if (asks) {
      expect(send).not.toHaveBeenCalled();
      const dialog = screen.getByRole("dialog");
      fireEvent.click(
        within(dialog).getByRole("button", {
          name: action === "Run now" ? "Run" : action,
        }),
      );
    }
    await waitFor(() => expect(send).toHaveBeenCalled());
  });

  test.each<[string, string | undefined, boolean]>([
    [
      "a reconciler of an extension has the tag of its source",
      "acme github.com/acme/osapi-backup@v0.4.0",
      true,
    ],
    ["a built-in has no tag", undefined, false],
  ])("%s", async (_, source, tagged) => {
    detail = { ...base, source };
    allowed = ["GetReconciler"];
    renderPage();
    await screen.findByText("Renames each machine.");
    expect(screen.queryByTitle(/^From the extension/) !== null).toBe(tagged);
  });

  test("the header says what it does, and the summary of its status", async () => {
    detail = {
      ...base,
      queue: 2,
      keys: 2,
      ready: 1,
      results: [
        ...base.results,
        { ...base.results[0], key: "agents.web-02", outcome: "ended" },
      ],
    };
    allowed = ["GetReconciler"];
    renderPage();
    expect(await screen.findByText("Renames each machine.")).toBeTruthy();
    for (const want of [
      "Runs on the controller that holds the lease: controller-01",
      "Ready 1/2",
      "Queue 2",
      "Errors 1",
    ]) {
      expect(screen.getByText(want)).toBeTruthy();
    }
    expect(screen.queryByText("Condition")).toBeNull();
  });

  test.each<[string, Partial<ReconcilerDetail>, string[]]>([
    ["leader", {}, ["Timeline", "Keys", "Raw"]],
    [
      "each",
      {
        mode: "each",
        process: "agent",
        runs_on: "each agent: web-01, web-02",
        hosts: [
          { host: "web-01", queue: 0, keys: 1 },
          { host: "web-02", queue: 0, keys: 1, last_error: "boom" },
        ],
      },
      ["Timeline", "Hosts", "Keys", "Raw"],
    ],
  ])("the tabs of a reconciler in mode %s", async (_, change, want) => {
    detail = { ...base, ...change };
    allowed = ["GetReconciler"];
    renderPage();
    await screen.findByRole("tab", { name: "Timeline" });
    expect(
      screen.getAllByRole("tab").map((t) => t.textContent?.replace(/\d+$/, "")),
    ).toEqual(want);
    if (change.mode === "each") {
      expect(
        screen.getByText(/Runs on each agent: web-01, web-02 1\/2/),
      ).toBeTruthy();
    }
  });

  test("Timeline is each result of the reconciler, also the older ones, and its changes", async () => {
    detail = base;
    allowed = ["GetReconciler", "GetTimeline"];
    getTimeline.mockClear();
    renderPage();
    expect(await screen.findByText("Paused reconciler hostname")).toBeTruthy();
    expect(screen.getAllByRole("listitem")).toHaveLength(3);
    expect(screen.getByText("agents.web-01")).toBeTruthy();
    expect(screen.getByText("agents.web-01: the job timed out")).toBeTruthy();
    expect(getTimeline.mock.calls[0][0]).toEqual({ reconciler: "hostname" });
  });

  test("Timeline reads nothing for a role that may not", async () => {
    detail = base;
    allowed = ["GetReconciler"];
    getTimeline.mockClear();
    renderPage();
    await screen.findByRole("tab", { name: "Timeline" });
    expect(screen.getByText("No events yet")).toBeTruthy();
    expect(getTimeline).not.toHaveBeenCalled();
  });

  test("Keys shows the result of each key", async () => {
    detail = base;
    allowed = ["GetReconciler"];
    renderPage();
    fireEvent.click(await screen.findByRole("tab", { name: /Keys/ }));
    expect(screen.getByText("agents.web-01")).toBeTruthy();
  });

  test("Raw shows the JSON that the API returned", async () => {
    detail = base;
    allowed = ["GetReconciler"];
    renderPage();
    fireEvent.click(await screen.findByRole("tab", { name: "Raw" }));
    expect(screen.getByText(/"AgentHostname"/)).toBeTruthy();
  });
});
