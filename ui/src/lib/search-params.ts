/** A value of a filter in the URL: an empty one is not in the URL. */
type Param = string | number | boolean | undefined;

/**
 * A copy of params with each key of patch set, as a page writes its filters
 * and its page to the URL. An empty string, 0, false or undefined deletes
 * the key, so the URL of a page with no filter has no parameter.
 */
export function patchParams(
  params: URLSearchParams,
  patch: Record<string, Param>,
): URLSearchParams {
  const next = new URLSearchParams(params);
  for (const [key, value] of Object.entries(patch)) {
    if (value === undefined || value === "" || value === 0 || value === false)
      next.delete(key);
    else next.set(key, String(value));
  }
  return next;
}
