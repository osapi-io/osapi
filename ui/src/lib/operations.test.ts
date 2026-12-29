import { describe, expect, test } from "bun:test";
import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";

// The OperationID type is a string, because the catalog of a build with an
// extension has the operations of the extension too. Thus TypeScript does not
// check an operation that the UI names, and this test does: each one is an
// operation of osapi in the full spec, which orval reads.
describe("the UI names only the operations that the spec has", () => {
  const src = join(import.meta.dir, "..");
  const spec = readFileSync(
    join(src, "../../internal/controller/api/gen/api.yaml"),
    "utf8",
  );
  const schema = spec.split("\n    OperationID:\n")[1]?.split(/\n {4}\S/)[0];
  const known = new Set(
    [...(schema ?? "").matchAll(/^ +- ([A-Z][A-Za-z0-9]*)$/gm)].map(
      (m) => m[1],
    ),
  );
  const files = readdirSync(src, { recursive: true, encoding: "utf8" }).filter(
    (f) =>
      /\.tsx?$/.test(f) &&
      !/\.(gen|test)\.tsx?$/.test(f) &&
      !f.startsWith("sdk/") &&
      !f.startsWith("test/"),
  );
  const named = files.flatMap((f) => {
    const text = readFileSync(join(src, f), "utf8");
    const direct = [
      ...text.matchAll(/(?:canCall\(\s*|operation:\s*)"([A-Za-z0-9]+)"/g),
    ].map((m) => m[1]);
    // const operation = undrain ? "UndrainAgent" : "DrainAgent";
    const chosen = [...text.matchAll(/operation\s*=\s*([^;\n]+)/g)].flatMap(
      (m) => [...m[1].matchAll(/"([A-Za-z0-9]+)"/g)].map((q) => q[1]),
    );
    return [...direct, ...chosen].map((op) => `${f}: ${op}`);
  });

  test("the spec lists the operations of osapi, and the UI names some", () => {
    expect(known.has("GetAgents")).toBe(true);
    expect(named.length).toBeGreaterThan(50);
  });

  test("each operation that the UI names is in the spec", () => {
    const unknown = named.filter((n) => !known.has(n.split(": ")[1]));
    expect(unknown).toEqual([]);
  });
});
