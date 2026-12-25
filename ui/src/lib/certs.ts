import type { PKICert } from "@/sdk/gen/schemas";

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
