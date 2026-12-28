import { describe, expect, mock, test } from "bun:test";
import type { ReactNode } from "react";
import { renderHook, waitFor } from "@testing-library/react";
import { AuthContext, type AuthState } from "@/lib/auth-context";

const sdk = "@/sdk/gen/extension-api-extension/extension-api-extension";
const real = await import(sdk);
const asked: unknown[] = [];
void mock.module(sdk, () => ({
  ...real,
  listExtensionApprovals: async (params: unknown) => {
    asked.push(params);
    return {
      status: 200,
      data: { items: [], total_items: 0, state_counts: { pending: 2 } },
    };
  },
}));

const { usePendingApprovals } = await import("@/hooks/use-pending-approvals");

const wrapper =
  (ops: string[]) =>
  ({ children }: { children: ReactNode }) => (
    <AuthContext.Provider
      value={
        { canCall: (op: string) => ops.includes(op) } as unknown as AuthState
      }
    >
      {children}
    </AuthContext.Provider>
  );

describe("usePendingApprovals", () => {
  test("is the pending of the state counts of the approval list", async () => {
    asked.length = 0;
    const { result } = renderHook(() => usePendingApprovals(), {
      wrapper: wrapper(["ListExtensionApprovals"]),
    });
    await waitFor(() => expect(result.current).toBe(2));
    expect(asked).toEqual([{ state: "pending" }]);
  });

  test("is null for a role that may not list the approvals, which asks nothing", () => {
    asked.length = 0;
    const { result } = renderHook(() => usePendingApprovals(), {
      wrapper: wrapper([]),
    });
    expect(result.current).toBeNull();
    expect(asked).toEqual([]);
  });
});
