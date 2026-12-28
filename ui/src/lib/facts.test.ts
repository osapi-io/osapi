import { describe, expect, test } from "bun:test";
import { factRows, flat } from "@/lib/facts";

const raid = { disks: 2, level: "raid1", members: ["sda", "sdb"] };

describe("flat", () => {
  test.each<[string, unknown, ReturnType<typeof flat>]>([
    ["a value is one line", 2, [{ key: "acme.raid", value: "2" }]],
    [
      "an object is one line for each key, in order",
      { level: "raid1", disks: 2 },
      [
        { key: "acme.raid.disks", value: "2" },
        { key: "acme.raid.level", value: "raid1" },
      ],
    ],
    [
      "a list is one line for each item, by its index",
      [{ name: "sda" }, true],
      [
        { key: "acme.raid.0.name", value: "sda" },
        { key: "acme.raid.1", value: "true" },
      ],
    ],
    ["a null is its text", null, [{ key: "acme.raid", value: "null" }]],
  ])("%s", (_, v, want) => {
    expect(flat("acme.raid", v)).toEqual(want);
  });
});

describe("factRows", () => {
  test("with the fields of the catalog each field has its type, and a nested one its lines", () => {
    expect(
      factRows("acme.raid", raid, [
        { name: "disks", type: "int" },
        { name: "members", type: "[]string" },
      ]),
    ).toEqual([
      { key: "acme.raid.disks", type: "int", value: "2" },
      { key: "acme.raid.members", type: "[]string", value: "0: sda\n1: sdb" },
      { key: "acme.raid.level", value: "raid1" },
    ]);
  });

  test("a field that the fact does not have is a dash", () => {
    expect(
      factRows("acme.raid", { disks: 2 }, [{ name: "spare", type: "bool" }]),
    ).toEqual([
      { key: "acme.raid.spare", type: "bool", value: "-" },
      { key: "acme.raid.disks", value: "2" },
    ]);
  });

  test("with no fields in the catalog each value is its text, one line for each dotted key", () => {
    expect(factRows("acme.raid", raid)).toEqual([
      { key: "acme.raid.disks", value: "2" },
      { key: "acme.raid.level", value: "raid1" },
      { key: "acme.raid.members.0", value: "sda" },
      { key: "acme.raid.members.1", value: "sdb" },
    ]);
  });

  test("a fact that is not an object is its text, with the fields or not", () => {
    expect(
      factRows("acme.tape", "lto", [{ name: "kind", type: "string" }]),
    ).toEqual([{ key: "acme.tape", value: "lto" }]);
  });
});
