import { describe, expect, mock, test } from "bun:test";
import type { ReactNode } from "react";
import { renderHook, waitFor } from "@testing-library/react";
import { AuthContext, type AuthState } from "@/lib/auth-context";

const sdk =
  "@/sdk/gen/agent-management-api-agent-operations/agent-management-api-agent-operations";
const real = await import(sdk);
const asked: unknown[] = [];
void mock.module(sdk, () => ({
  ...real,
  getAgents: async (params: { target?: string }) => {
    asked.push(params);
    return {
      status: 200,
      data: {
        items:
          params.target === "group:web"
            ? [{ hostname: "web-dev-01", labels: { group: "web.dev" } }]
            : [],
      },
    };
  },
}));

const { useTargetAgents } = await import("@/hooks/use-agents");

const auth = {
  canCall: (op: string) => op === "GetAgents",
} as unknown as AuthState;

const wrapper = ({ children }: { children: ReactNode }) => (
  <AuthContext.Provider value={auth}>{children}</AuthContext.Provider>
);

describe("useTargetAgents", () => {
  test("asks the agent list for the agents of each target", async () => {
    asked.length = 0;
    const { result } = renderHook(() => useTargetAgents(["group:web"]), {
      wrapper,
    });
    await waitFor(() =>
      expect(result.current["group:web"]?.map((a) => a.hostname)).toEqual([
        "web-dev-01",
      ]),
    );
    expect(asked).toEqual([{ target: "group:web" }]);
  });
});
