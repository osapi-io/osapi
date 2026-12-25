import { afterEach, describe, expect, mock, test } from "bun:test";
import { setAuthToken } from "@/lib/auth-token";
import { SESSION_EXPIRED, apiFetch } from "@/sdk/fetch";

const realFetch = globalThis.fetch;

afterEach(() => {
  globalThis.fetch = realFetch;
  setAuthToken(null);
});

describe("apiFetch", () => {
  test.each<[string, number, string | null, RequestInit | undefined, boolean]>([
    ["a 401 to the token of the session expires it", 401, "t", undefined, true],
    [
      "a 401 to a token of its own, as sign-in sends, does not",
      401,
      "t",
      { headers: { Authorization: "Bearer other" } },
      false,
    ],
    ["a 401 with no session does not", 401, null, undefined, false],
    ["a 403 does not", 403, "t", undefined, false],
  ])("%s", async (_, status, token, options, expired) => {
    setAuthToken(token);
    globalThis.fetch = mock(
      async () => new Response(JSON.stringify({ error: "no" }), { status }),
    ) as unknown as typeof globalThis.fetch;
    const onExpired = mock(() => {});
    window.addEventListener(SESSION_EXPIRED, onExpired);
    const res = await apiFetch<{ status: number; data: unknown }>(
      "/api/health/status",
      options,
    );
    window.removeEventListener(SESSION_EXPIRED, onExpired);
    expect(res.status).toBe(status);
    expect(res.data).toEqual({ error: "no" });
    expect(onExpired).toHaveBeenCalledTimes(expired ? 1 : 0);
  });
});
