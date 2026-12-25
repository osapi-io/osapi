import type { PKICert } from "@/sdk/gen/schemas";

/** The days left below which a certificate needs attention. */
export const CERT_WARN_DAYS = 30;

/** CertSummary is what the dashboard says about the certificates. */
export interface CertSummary {
  /** The certificate that expires first, of those that osapi read. */
  soonest?: PKICert;
  /** How many osapi read, and how many the fleet has. */
  ok: number;
  total: number;
}

/**
 * certSummary is the certificate that expires first, of the ones that
 * osapi read, and the count of those. A certificate that a host has not
 * made is not one that expires.
 */
export function certSummary(items: PKICert[]): CertSummary {
  const read = items.filter(
    (c) => c.state === "ok" && typeof c.days_left === "number",
  );
  const soonest = read.reduce<PKICert | undefined>(
    (min, c) =>
      min === undefined || (c.days_left ?? 0) < (min.days_left ?? 0) ? c : min,
    undefined,
  );
  return { soonest, ok: read.length, total: items.length };
}

/**
 * certStatus is the status of a certificate: valid, expiring with less than
 * CERT_WARN_DAYS left, expired, or unknown when osapi could not read it.
 */
export function certStatus(
  c: PKICert,
): "valid" | "expiring" | "expired" | "unknown" {
  if (c.state !== "ok" || c.days_left === undefined) return "unknown";
  if (c.days_left < 0) return "expired";
  return c.days_left < CERT_WARN_DAYS ? "expiring" : "valid";
}

/** When a certificate expires, in words: in 89 days, in 4 years, 2 days ago. */
export function expiresIn(days: number): string {
  const n = Math.abs(days);
  const years = Math.floor(n / 365);
  const words =
    n < 365
      ? `${n} ${n === 1 ? "day" : "days"}`
      : `${years} ${years === 1 ? "year" : "years"}`;
  return days < 0 ? `${words} ago` : `in ${words}`;
}

/** The source of a certificate in words: from a file, or self-signed. */
export function certSource(source: string): string {
  return source === "cert_file" ? "from a file" : source;
}

/** The path of the page of a certificate. */
export function certPath(c: PKICert): string {
  return `/certificates/${encodeURIComponent(c.hostname)}/${encodeURIComponent(c.name)}`;
}
