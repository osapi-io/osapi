import { describe, expect, test } from "bun:test";
import { fireEvent, render, screen } from "@testing-library/react";
import { ReconcilerDetail } from "@/components/domain/reconciler-detail";
import type { ReconcilerDetail as Detail } from "@/sdk/gen/schemas";
import { WithCatalog } from "@/test/with-catalog";

const leader: Detail = {
  name: "hostname",
  kind: "AgentHostname",
  process: "controller",
  mode: "leader",
  leader: "controller-01",
  paused: false,
  no_pause: false,
  queue: 0,
  keys: 2,
  results: [
    {
      key: "agents.web-01",
      host: "controller-01",
      outcome: "done",
      retries: 0,
      time: "2026-01-15T09:59:30Z",
    },
    {
      key: "agents.web-02",
      host: "controller-01",
      outcome: "ended",
      error: "the hostname is held",
      retries: 0,
      time: "2026-01-15T09:59:30Z",
    },
  ],
};

const each: Detail = {
  ...leader,
  name: "revocation",
  mode: "each",
  leader: "each",
  hosts: [
    { host: "controller-01", queue: 0, keys: 1 },
    {
      host: "controller-02",
      queue: 0,
      keys: 1,
      last_error: "read the account: file does not exist",
    },
  ],
};

describe("ReconcilerDetail", () => {
  test("shows the result of each key with the host that ran it", () => {
    render(<ReconcilerDetail detail={leader} />, { wrapper: WithCatalog });
    expect(screen.getByText("agents.web-01")).toBeTruthy();
    expect(screen.getAllByText("controller-01")).toHaveLength(2);
    expect(screen.getByText("ended")).toBeTruthy();
    expect(screen.getByText("the hostname is held")).toBeTruthy();
    expect(screen.getByText("none")).toBeTruthy();
  });

  test("shows the note that the reconciler gives a key", () => {
    const [first] = leader.results ?? [];
    const results = [{ ...first, outcome: "requeue", note: "pending removal" }];
    render(<ReconcilerDetail detail={{ ...leader, results }} />, {
      wrapper: WithCatalog,
    });
    expect(screen.getByText("pending removal")).toBeTruthy();
  });

  test("shows the revision that the reconcile read", () => {
    const [first] = leader.results ?? [];
    const results = [{ ...first, revision: 47 }];
    render(<ReconcilerDetail detail={{ ...leader, results }} />, {
      wrapper: WithCatalog,
    });
    expect(screen.getByText("47")).toBeTruthy();
  });

  test("shows the hosts only when the answer has them", () => {
    render(<ReconcilerDetail detail={leader} />, { wrapper: WithCatalog });
    expect(screen.queryByText(/^Hosts/)).toBeNull();
  });

  test("shows the table of the hosts of a reconciler in mode each", () => {
    render(<ReconcilerDetail detail={each} />, { wrapper: WithCatalog });
    expect(screen.getByText("Hosts (2)")).toBeTruthy();
    expect(
      screen.getByTitle("read the account: file does not exist"),
    ).toBeTruthy();
  });

  test("says when no key was reconciled yet", () => {
    render(<ReconcilerDetail detail={{ ...leader, results: [] }} />, {
      wrapper: WithCatalog,
    });
    expect(screen.getByText("No key was reconciled yet.")).toBeTruthy();
  });

  test("has no Run without its handler", () => {
    render(<ReconcilerDetail detail={leader} />, { wrapper: WithCatalog });
    expect(screen.queryByTitle("Run agents.web-01 now")).toBeNull();
  });

  test("runs the key of a result with its handler", () => {
    const ran: string[] = [];
    render(
      <ReconcilerDetail detail={leader} onRun={(key) => ran.push(key)} />,
      { wrapper: WithCatalog },
    );
    fireEvent.click(screen.getByTitle("Run agents.web-02 now"));
    expect(ran).toEqual(["agents.web-02"]);
  });

  test("shows queued for a key whose run the API took", () => {
    render(
      <ReconcilerDetail
        detail={leader}
        onRun={() => {}}
        queued={new Set(["agents.web-01"])}
      />,
      { wrapper: WithCatalog },
    );
    expect(screen.getByText("queued")).toBeTruthy();
    expect(screen.queryByTitle("Run agents.web-01 now")).toBeNull();
    expect(screen.getByTitle("Run agents.web-02 now")).toBeTruthy();
  });
});
