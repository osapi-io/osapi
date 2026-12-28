import { describe, expect, test } from "bun:test";
import type { ReactNode } from "react";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import {
  ReconcilerHosts,
  ReconcilerKeys,
} from "@/components/domain/reconciler-detail";
import type { ReconcilerDetail as Detail } from "@/sdk/gen/schemas";
import { WithCatalog } from "@/test/with-catalog";

// A host links to the page of its process: the tables need a router.
const wrapper = ({ children }: { children: ReactNode }) => (
  <MemoryRouter>
    <WithCatalog>{children}</WithCatalog>
  </MemoryRouter>
);

const leader: Detail = {
  name: "hostname",
  description: "Renames each machine.",
  kind: "AgentHostname",
  process: "controller",
  mode: "leader",
  leader: "controller-01",
  runs_on: "the controller that holds the lease: controller-01",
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
    { host: "controller-01", queue: 0, keys: 1, ready: 1 },
    {
      host: "controller-02",
      queue: 0,
      keys: 1,
      last_error: "read the account: file does not exist",
    },
  ],
};

describe("ReconcilerKeys and ReconcilerHosts", () => {
  test("shows the result of each key with the host that ran it", () => {
    render(<ReconcilerKeys detail={leader} />, { wrapper });
    expect(screen.getByText("agents.web-01")).toBeTruthy();
    expect(screen.getAllByText("controller-01")).toHaveLength(2);
    expect(screen.getByText("ended")).toBeTruthy();
    expect(screen.getByText("the hostname is held")).toBeTruthy();
    expect(screen.getByText("none")).toBeTruthy();
  });

  test("shows the note that the reconciler gives a key", () => {
    const [first] = leader.results ?? [];
    const results = [{ ...first, outcome: "requeue", note: "pending removal" }];
    render(<ReconcilerKeys detail={{ ...leader, results }} />, {
      wrapper,
    });
    expect(screen.getByText("pending removal")).toBeTruthy();
  });

  test("shows the revision that the reconcile read", () => {
    const [first] = leader.results ?? [];
    const results = [{ ...first, revision: 47 }];
    render(<ReconcilerKeys detail={{ ...leader, results }} />, {
      wrapper,
    });
    expect(screen.getByText("47")).toBeTruthy();
  });

  test("shows the table of the hosts of a reconciler in mode each", () => {
    render(<ReconcilerHosts hosts={each.hosts!} process="controller" />, {
      wrapper,
    });
    // Each host links to the page of the process that runs the reconciler.
    expect(
      screen.getByRole("link", { name: "controller-02" }).getAttribute("href"),
    ).toBe("/controller/controller-02");
    // The keys ready of the keys on each host; the API leaves out a 0.
    const ready = screen
      .getAllByRole("row")
      .slice(1)
      .map((r) => within(r).getAllByRole("cell")[2].textContent);
    expect(ready).toEqual(["1/1", "0/1"]);
    expect(
      screen.getByTitle("read the account: file does not exist"),
    ).toBeTruthy();
  });

  test("says when no key was reconciled yet", () => {
    render(<ReconcilerKeys detail={{ ...leader, results: [] }} />, {
      wrapper,
    });
    expect(screen.getByText("No key was reconciled yet.")).toBeTruthy();
  });

  test("has no Run without its handler", () => {
    render(<ReconcilerKeys detail={leader} />, { wrapper });
    expect(
      screen.queryByRole("button", { name: "Actions for agents.web-01" }),
    ).toBeNull();
  });

  test("runs the key of a result with its handler, after the question", async () => {
    const ran: string[] = [];
    render(
      <ReconcilerKeys detail={leader} onRun={(key) => void ran.push(key)} />,
      { wrapper },
    );
    fireEvent.click(
      screen.getByRole("button", { name: "Actions for agents.web-02" }),
    );
    fireEvent.click(screen.getByRole("menuitem", { name: "Run now" }));
    expect(ran).toEqual([]);
    fireEvent.click(
      within(screen.getByRole("dialog")).getByRole("button", { name: "Run" }),
    );
    await new Promise((r) => setTimeout(r, 0));
    expect(ran).toEqual(["agents.web-02"]);
  });

  test("shows queued for a key whose run the API took", () => {
    render(
      <ReconcilerKeys
        detail={leader}
        onRun={() => {}}
        queued={new Set(["agents.web-01"])}
      />,
      { wrapper },
    );
    expect(screen.getByText("queued")).toBeTruthy();
    expect(
      screen.queryByRole("button", { name: "Actions for agents.web-01" }),
    ).toBeNull();
    expect(
      screen.getByRole("button", { name: "Actions for agents.web-02" }),
    ).toBeTruthy();
  });

  test("a key that is a machine ID shows the key name of the API", () => {
    const id = "238f027c5e1a4c0f9d3b6a7e8c1d2f30";
    const [first] = leader.results ?? [];
    render(
      <ReconcilerKeys
        detail={{
          ...leader,
          results: [{ ...first, key: id, key_name: "web-01" }],
        }}
      />,
      { wrapper },
    );
    expect(screen.getByText("web-01").getAttribute("title")).toBe(id);
  });
});
