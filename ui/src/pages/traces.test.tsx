import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { WithCatalog } from "@/test/with-catalog";

const span = (
  id: string,
  name: string,
  at: string,
  ms: number,
  status = "ok",
) => ({
  name,
  on: "controller",
  status,
  detail: "",
  span: {
    span_id: id,
    start_time: at,
    duration_ms: ms,
    status: status === "error" ? "error" : "ok",
  },
});

const telemetryPath =
  "@/sdk/gen/telemetry-api-telemetry/telemetry-api-telemetry";
const realTelemetry = await import(telemetryPath);
const reads: unknown[] = [];
void mock.module(telemetryPath, () => ({
  ...realTelemetry,
  getTrace: async (id: string, params: unknown) => {
    reads.push([id, params]);
    if (id !== "abc") return { status: 404, data: { error: "not found" } };
    return {
      status: 200,
      data: {
        started: "2026-12-20T10:00:00Z",
        services: ["controller", "agent"],
        failed_spans: 1,
        nats_calls: 3,
        nats_time: "4ms",
        spans: [
          {
            ...span("1", "POST /api/job", "2026-12-20T10:00:00Z", 30),
            children: [
              span("2", "job.process", "2026-12-20T10:00:00.010Z", 10, "error"),
            ],
          },
        ],
      },
    };
  },
}));

const { Traces } = await import("@/pages/traces");
const { TracePage } = await import("@/pages/trace");

const auth = {
  canCall: (op: string) => op === "GetTrace",
} as unknown as AuthState;

function show(path: string) {
  render(
    <MemoryRouter initialEntries={[path]}>
      <AuthContext.Provider value={auth}>
        <WithCatalog>
          <Routes>
            <Route path="/traces" element={<Traces />} />
            <Route path="/traces/:id" element={<TracePage />} />
          </Routes>
        </WithCatalog>
      </AuthContext.Provider>
    </MemoryRouter>,
  );
}

describe("Traces", () => {
  test("the list tells what a trace is and where its ID comes from", () => {
    show("/traces");
    expect(screen.getByRole("heading", { name: "Traces" })).toBeTruthy();
    expect(screen.getByText(/traceresponse header/)).toBeTruthy();
    expect(screen.getByText(/after the job ID/)).toBeTruthy();
  });

  test("the search opens the page of the trace", async () => {
    show("/traces");
    fireEvent.change(screen.getByRole("textbox", { name: "Trace ID" }), {
      target: { value: " ABC " },
    });
    fireEvent.click(screen.getByRole("button", { name: "Open" }));
    expect(await screen.findByText("POST /api/job")).toBeTruthy();
  });
});

describe("TracePage", () => {
  test("a breadcrumb, the status, and the span tree as its Overview", async () => {
    show("/traces/abc");
    expect(await screen.findByText("POST /api/job")).toBeTruthy();
    expect(
      screen.getByRole("link", { name: "Traces" }).getAttribute("href"),
    ).toBe("/traces");
    expect(screen.getByText(/1 failed span/)).toBeTruthy();
    // The child is under its parent, with its tree line.
    expect(screen.getByText("job.process").parentElement!.textContent).toBe(
      "└─ job.process",
    );
    expect(screen.getAllByRole("tab").map((t) => t.textContent)).toEqual([
      "Overview2",
      "Raw",
    ]);
  });

  test("the NATS calls show on request", async () => {
    reads.length = 0;
    show("/traces/abc");
    fireEvent.click(await screen.findByLabelText(/Show 3 NATS calls/));
    expect(reads.at(-1)).toEqual(["abc", { all: true }]);
  });

  test("a trace that the store does not have is an error", async () => {
    show("/traces/nope");
    expect((await screen.findByRole("alert")).textContent).toContain(
      "not found",
    );
  });
});
