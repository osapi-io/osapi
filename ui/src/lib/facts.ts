import type { CatalogFactField } from "@/sdk/gen/schemas";

/** One line of the facts of a host: a key, its type when known, its value. */
export interface FactRow {
  key: string;
  /** The Go type of a field of a gohai extension, from the catalog. */
  type?: string;
  /** The text of the value; a nested value has one line for each key. */
  value: string;
}

/** The text of one value of JSON, as the CLI prints it. */
function text(v: unknown): string {
  return typeof v === "string" ? v : JSON.stringify(v);
}

/**
 * flat is each value in v under its dotted key, such as acme.raid.disks.0,
 * as gohai's Facts.Flat gives them, with the keys of an object in order.
 */
export function flat(key: string, v: unknown): FactRow[] {
  if (Array.isArray(v)) {
    return v.flatMap((item, i) => flat(`${key}.${i}`, item));
  }
  if (v !== null && typeof v === "object") {
    return Object.keys(v)
      .sort()
      .flatMap((k) => flat(`${key}.${k}`, (v as Record<string, unknown>)[k]));
  }
  return [{ key, value: text(v) }];
}

/**
 * factRows are the lines of the fact of the gohai extension name. With the
 * fields of the catalog, each field is one line with its type, and a nested
 * value has one line for each dotted key in it. A key that the fields do not
 * name, and a fact with no fields, are each value as its text: the page
 * never hides a fact that it cannot type.
 */
export function factRows(
  name: string,
  value: unknown,
  fields?: readonly CatalogFactField[],
): FactRow[] {
  const obj =
    value !== null && typeof value === "object" && !Array.isArray(value)
      ? (value as Record<string, unknown>)
      : undefined;
  if (!fields?.length || !obj) return flat(name, value);
  const typed: FactRow[] = fields.map((f) => {
    const key = `${name}.${f.name}`;
    if (!(f.name in obj)) return { key, type: f.type, value: "-" };
    const lines = flat(key, obj[f.name]);
    if (lines.length === 1 && lines[0].key === key) {
      return { key, type: f.type, value: lines[0].value };
    }
    return {
      key,
      type: f.type,
      value: lines
        .map((l) => `${l.key.slice(key.length + 1)}: ${l.value}`)
        .join("\n"),
    };
  });
  const named = new Set(fields.map((f) => f.name));
  const rest = Object.keys(obj)
    .filter((k) => !named.has(k))
    .sort()
    .flatMap((k) => flat(`${name}.${k}`, obj[k]));
  return [...typed, ...rest];
}
