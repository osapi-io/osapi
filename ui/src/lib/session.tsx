import { useState, useCallback, useEffect, type ReactNode } from "react";
import { setAuthToken as setAuthTokenValue } from "@/lib/auth-token";
import { SessionContext } from "@/lib/session-context";
import { jwtClaimStrings } from "@/lib/jwt";
import { SESSION_EXPIRED } from "@/sdk/fetch";

const STORAGE_KEY_TOKEN = "osapi-token";

// Token from env var (set in .env.local). When it is set, sign-in is skipped.
const ENV_TOKEN = import.meta.env.OSAPI_BEARER_TOKEN || "";

/**
 * SessionProvider keeps the token. It needs no catalog, so the sign-in page
 * works before the catalog loads. When the API refuses the token, it clears
 * the token, and the sign-in page says that the session expired.
 */
export function SessionProvider({ children }: { children: ReactNode }) {
  const [token, setTokenState] = useState<string | null>(() => {
    return ENV_TOKEN || localStorage.getItem(STORAGE_KEY_TOKEN) || null;
  });

  const tokenRoles = token ? jwtClaimStrings(token, "roles") : [];
  const tokenTargets = token ? jwtClaimStrings(token, "targets") : [];
  const isAuthenticated = token !== null && tokenRoles.length > 0;

  const [notice, setNotice] = useState<string | null>(null);

  const setToken = useCallback((t: string) => {
    setAuthTokenValue(t);
    setTokenState(t);
    setNotice(null);
    localStorage.setItem(STORAGE_KEY_TOKEN, t);
  }, []);

  const clearToken = useCallback(() => {
    setAuthTokenValue(null);
    setTokenState(null);
    localStorage.removeItem(STORAGE_KEY_TOKEN);
  }, []);

  useEffect(() => {
    const expire = () => {
      clearToken();
      setNotice("Your session expired. Sign in again.");
    };
    window.addEventListener(SESSION_EXPIRED, expire);
    return () => window.removeEventListener(SESSION_EXPIRED, expire);
  }, [clearToken]);

  return (
    <SessionContext.Provider
      value={{
        isAuthenticated,
        token,
        tokenRoles,
        tokenTargets,
        notice,
        setToken,
        clearToken,
      }}
    >
      {children}
    </SessionContext.Provider>
  );
}
