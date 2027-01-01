import { describe, expect, test, mock } from "bun:test";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { PendingEntry } from "@/sdk/gen/schemas";

const detail = {
  hostname: "web-1",
  status: "ok",
  job: "job-1",
  started: "2026-01-01T00:00:00Z",
  rescue_at: "2026-01-01T00:01:30Z",
  rescue: [
    "remove /etc/netplan/osapi-dns.yaml",
    "run netplan apply --state with the tried config",
  ],
};
let answer: { status: number; data: { results: unknown[] } } = {
  status: 200,
  data: { results: [detail] },
};
// list is the answer of the pending changes of the host.
let list: { status: number; data: unknown } = {
  status: 200,
  data: { results: [] },
};
void mock.module(
  "@/sdk/gen/pending-api-pending-operations/pending-api-pending-operations",
  () => ({
    getNodePendingByKey: async () => answer,
    getNodePending: async () => list,
  }),
);

const { formatLeft: left } = await import("@/lib/format");
const { PendingBadge, PendingList } =
  await import("@/components/domain/pending-changes");

const change: PendingEntry = {
  hostname: "web-1",
  status: "ok",
  job: "job-1",
  behavior: "netplan",
  summary: "update /etc/netplan/osapi-dns.yaml",
  rescue_at: new Date(Date.now() + 75000).toISOString(),
};

describe("left", () => {
  test("gives minutes and seconds until the rescue", () => {
    expect(
      left("2026-01-01T00:01:05Z", Date.parse("2026-01-01T00:00:00Z")),
    ).toBe("1m 05s");
  });
  test("gives seconds under a minute, and 0s once it passed", () => {
    expect(
      left("2026-01-01T00:00:09Z", Date.parse("2026-01-01T00:00:00Z")),
    ).toBe("9s");
    expect(
      left("2026-01-01T00:00:00Z", Date.parse("2026-01-01T00:01:00Z")),
    ).toBe("0s");
    expect(left(undefined, 0)).toBe("-");
  });
});

describe("PendingBadge", () => {
  test("shows nothing for a host with no pending change", () => {
    const { container } = render(<PendingBadge hostname="web-1" count={0} />);
    expect(container.textContent).toBe("");
  });
  test("says unknown when the agent could not read its changes", () => {
    const { container } = render(
      <PendingBadge hostname="web-1" count={null} />,
    );
    expect(container.textContent).toBe("pending unknown");
  });
  test("shows the count and opens the list that it reads from the host", async () => {
    list = {
      status: 200,
      data: { results: [change, { hostname: "web-1", status: "ok" }] },
    };
    render(<PendingBadge hostname="web-1" count={1} />);
    fireEvent.click(screen.getByText("1 pending"));
    expect(screen.getByText("Pending changes on web-1")).toBeDefined();
    await waitFor(() => screen.getByText("update /etc/netplan/osapi-dns.yaml"));
    expect(screen.getAllByRole("row")).toHaveLength(2);
  });
  test("says why the list could not be read", async () => {
    list = { status: 403, data: { error: "the token cannot read pending" } };
    render(<PendingBadge hostname="web-1" count={2} />);
    fireEvent.click(screen.getByText("2 pending"));
    await waitFor(() => screen.getByText("the token cannot read pending"));
  });
});

describe("PendingList", () => {
  test("a change shows what its rescue does, in order", async () => {
    answer = { status: 200, data: { results: [detail] } };
    render(
      <PendingList hostname="web-1" changes={[change]} now={Date.now()} />,
    );
    fireEvent.click(screen.getByText("update /etc/netplan/osapi-dns.yaml"));
    await waitFor(() => screen.getByText("What the rescue does"));
    expect(
      screen.getByText("run netplan apply --state with the tried config"),
    ).toBeDefined();
  });
  test("a change that is gone says its job has the result", async () => {
    answer = { status: 404, data: { results: [] } };
    render(
      <PendingList hostname="web-1" changes={[change]} now={Date.now()} />,
    );
    fireEvent.click(screen.getByText("update /etc/netplan/osapi-dns.yaml"));
    await waitFor(() => screen.getByText(/no longer pending/));
  });
});
