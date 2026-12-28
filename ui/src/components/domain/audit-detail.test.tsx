import { describe, expect, test } from "bun:test";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { AuditDetail } from "@/components/domain/audit-detail";
import type { AuditEntry } from "@/sdk/gen/schemas";

const entry = (e: Partial<AuditEntry>): AuditEntry => ({
  id: "e",
  user: "ops@example.com",
  actor: "user",
  method: "",
  path: "",
  what: "",
  response_code: 200,
  result: "ok",
  duration_ms: 0,
  roles: [],
  source_ip: "192.0.2.1",
  timestamp: "2026-12-20T10:00:00Z",
  ...e,
});

describe("AuditDetail", () => {
  test.each<[string, Partial<AuditEntry>, string[], string[]]>([
    [
      "a request of a user shows its method and its path",
      { method: "POST", path: "/api/pki/key" },
      ["Method:", "Path:"],
      ["Actor:", "Target:"],
    ],
    [
      "a change of another actor shows the actor and the target",
      { actor: "system", user: "controller", target: "nats" },
      ["Actor:", "Target:"],
      ["Method:", "Path:"],
    ],
  ])("%s", (_, e, shown, hidden) => {
    render(<AuditDetail entry={entry(e)} />, { wrapper: MemoryRouter });
    for (const k of shown) expect(screen.getByText(k)).toBeTruthy();
    for (const k of hidden) expect(screen.queryByText(k)).toBeNull();
  });

  test("an agent is its hostname, a link to the page of the agent", () => {
    render(
      <AuditDetail
        entry={entry({
          actor: "agent",
          user: "238f027c5e1a4c0f9d3b6a7e8c1d2f30",
          hostname: "web-01",
        })}
      />,
      { wrapper: MemoryRouter },
    );
    expect(
      screen.getByRole("link", { name: "web-01" }).getAttribute("href"),
    ).toBe("/agents/web-01");
  });
});
