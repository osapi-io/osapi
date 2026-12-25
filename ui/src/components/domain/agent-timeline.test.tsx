import { describe, expect, test } from "bun:test";
import { fireEvent, render, screen } from "@testing-library/react";
import { AgentTimeline } from "@/components/domain/agent-timeline";
import type { TimelineEvent } from "@/sdk/gen/schemas";

const events: TimelineEvent[] = [
  { timestamp: "2026-11-25T10:00:00Z", event: "started", message: "v1.2.0" },
  {
    timestamp: "2026-11-25T11:00:00Z",
    event: "config_applied",
    message: "config version 2, labels group=web",
  },
  {
    timestamp: "2026-11-25T09:00:00Z",
    event: "drain",
    error: "the agent did not stop",
  },
];

describe("AgentTimeline", () => {
  test("shows the events newest first, with an error in place of a message", () => {
    const { container } = render(<AgentTimeline events={events} />);
    const names = [...container.querySelectorAll("li")].map(
      (row) => row.querySelector("div > span")!.textContent,
    );
    expect(names).toEqual(["config_applied", "started", "drain"]);
    expect(screen.getByText("the agent did not stop")).toBeTruthy();
  });

  test("orders by time, also when the fractions of the timestamps differ in length", () => {
    const { container } = render(
      <AgentTimeline
        events={[
          { timestamp: "2026-11-25T17:04:56.1-08:00", event: "undrain" },
          { timestamp: "2026-11-25T12:26:40.123456-08:00", event: "started" },
        ]}
      />,
    );
    const names = [...container.querySelectorAll("li")].map(
      (row) => row.querySelector("div > span")!.textContent,
    );
    expect(names).toEqual(["undrain", "started"]);
  });

  test("shows the newest eight, and all on request", () => {
    const many = Array.from({ length: 12 }, (_, i) => ({
      timestamp: `2026-11-25T10:${String(i).padStart(2, "0")}:00Z`,
      event: "started",
      message: `started, version v${i}`,
    }));
    const { container } = render(<AgentTimeline events={many} />);
    expect(container.querySelectorAll("li").length).toBe(8);
    expect(screen.getByText("version v11")).toBeTruthy();
    fireEvent.click(screen.getByText("Show all 12"));
    expect(container.querySelectorAll("li").length).toBe(12);
  });

  test("folds a stop and its start into a restart, and shows a rename as old → new", () => {
    const { container } = render(
      <AgentTimeline
        events={[
          {
            timestamp: "2026-11-25T10:00:05Z",
            event: "started",
            message: "started, version v2",
          },
          {
            timestamp: "2026-11-25T10:00:00Z",
            event: "stopped",
            message: "stopped",
          },
          {
            timestamp: "2026-11-25T09:00:00Z",
            event: "hostname_changed",
            message: "hostname changed from ubuntu-1 to web-01",
            actor: { kind: "user", name: "ops@example.com" },
          },
        ]}
      />,
    );
    expect(container.querySelectorAll("li").length).toBe(2);
    expect(screen.getByText("version v2")).toBeTruthy();
    expect(screen.getByText("renamed")).toBeTruthy();
    expect(
      screen.getByText("ubuntu-1 → web-01, by user ops@example.com"),
    ).toBeTruthy();
  });

  test("a refused result is an error on the rail", () => {
    const { container } = render(
      <AgentTimeline
        events={[
          {
            timestamp: "2026-11-26T10:00:00Z",
            event: "refused",
            message:
              "the controller refused the result: its signature is not the key that the controller admitted for debian-lts",
          },
        ]}
      />,
    );
    expect(container.querySelector(".bg-status-error")).toBeTruthy();
  });

  test("names who made an event, except the agent itself", () => {
    render(
      <AgentTimeline
        events={[
          {
            timestamp: "2026-11-26T10:00:03Z",
            event: "rejected",
            message: "rejected: unknown host",
            actor: { kind: "user", name: "ops@example.com" },
          },
          {
            timestamp: "2026-11-26T10:00:02Z",
            event: "admitted",
            message: "admitted",
            actor: { kind: "join-token", name: "1a2b3c4d" },
          },
          {
            timestamp: "2026-11-26T10:00:01Z",
            event: "deleted",
            message: "deleted",
            actor: { kind: "reconciler", name: "reconciler:cluster" },
          },
          {
            timestamp: "2026-11-26T10:00:00Z",
            event: "cordoned",
            message: "All jobs completed",
            actor: { kind: "agent", name: "m-1" },
          },
        ]}
      />,
    );
    expect(
      screen.getByText("unknown host, by user ops@example.com"),
    ).toBeTruthy();
    expect(screen.getByText("by join-token 1a2b3c4d")).toBeTruthy();
    expect(screen.getByText("by reconciler reconciler:cluster")).toBeTruthy();
    expect(screen.getByText("All jobs completed")).toBeTruthy();
  });

  test("an agent with no events says so", () => {
    render(<AgentTimeline events={[]} />);
    expect(screen.getByText("No events")).toBeTruthy();
  });
});
