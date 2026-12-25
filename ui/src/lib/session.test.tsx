import { describe, expect, test } from "bun:test";
import { act, render, screen } from "@testing-library/react";
import { SessionProvider } from "@/lib/session";
import { useSession } from "@/hooks/use-session";
import { SESSION_EXPIRED } from "@/sdk/fetch";

const token = `e30.${btoa(JSON.stringify({ roles: ["admin"] })).replace(/=+$/, "")}.sig`;

function Probe() {
  const { isAuthenticated, notice, setToken } = useSession();
  return (
    <>
      <p>{isAuthenticated ? "signed in" : (notice ?? "signed out")}</p>
      <button type="button" onClick={() => setToken(token)}>
        sign in
      </button>
    </>
  );
}

describe("SessionProvider", () => {
  test("a refused token goes back to sign-in, which says why", () => {
    render(
      <SessionProvider>
        <Probe />
      </SessionProvider>,
    );
    act(() => screen.getByText("sign in").click());
    expect(screen.getByText("signed in")).toBeTruthy();

    act(() => {
      window.dispatchEvent(new Event(SESSION_EXPIRED));
    });
    expect(
      screen.getByText("Your session expired. Sign in again."),
    ).toBeTruthy();
    expect(localStorage.getItem("osapi-token")).toBeNull();

    act(() => screen.getByText("sign in").click());
    expect(screen.getByText("signed in")).toBeTruthy();
  });
});
