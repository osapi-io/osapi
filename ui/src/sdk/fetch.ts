import { getAuthToken } from "@/lib/auth-token";

const API_BASE_URL = import.meta.env.OSAPI_API_URL || "";

/**
 * The event that apiFetch sends on window when the API refuses the token of
 * the session with a 401: the token expired, or the controller does not
 * accept it now. SessionProvider then shows the sign-in page.
 */
export const SESSION_EXPIRED = "osapi:session-expired";

export const apiFetch = async <T>(
  url: string,
  options?: RequestInit,
): Promise<T> => {
  const headers: Record<string, string> = {};

  // Do not set Content-Type for FormData. The browser sets it with the boundary.
  const isFormData = options?.body instanceof FormData;
  if (!isFormData) {
    headers["Content-Type"] = "application/json";
  }

  const token = getAuthToken();
  if (token) {
    headers["Authorization"] = `Bearer ${token}`;
  }

  const own = options?.headers as Record<string, string> | undefined;
  const res = await fetch(`${API_BASE_URL}${url}`, {
    ...options,
    headers: {
      ...headers,
      ...own,
    },
  });

  // The sign-in page sends its own token to check it, and reads the 401
  // itself.
  if (res.status === 401 && token && !own?.Authorization) {
    window.dispatchEvent(new Event(SESSION_EXPIRED));
  }

  return {
    data: await body(res),
    status: res.status,
    headers: res.headers,
  } as T;
};

// body is a response's JSON, or undefined when it has none, as a 204 does.
// A body that is not JSON, such as a proxy's error page, comes back as an
// error message, so a caller shows it rather than a parse error.
async function body(res: Response): Promise<unknown> {
  const text = await res.text();
  if (text === "") return undefined;
  try {
    return JSON.parse(text);
  } catch {
    return { error: text };
  }
}
