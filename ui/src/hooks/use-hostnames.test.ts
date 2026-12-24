import { describe, expect, test } from "bun:test";
import { hostnameMap, hostnameOf } from "@/hooks/use-hostnames";

const id1 = "238f027c5e1a4c0f9d3b6a7e8c1d2f30";
const id2 = "9a1b2c3d4e5f60718293a4b5c6d7e8f9";

describe("hostnameMap", () => {
  test.each<
    [
      string,
      { machine_id?: string; hostname: string }[],
      { machine_id: string; hostname: string }[],
      [string, string][],
    ]
  >([
    [
      "an agent gives its hostname",
      [{ machine_id: id1, hostname: "web-01" }],
      [],
      [[id1, "web-01"]],
    ],
    [
      "an admission record gives the hostname of a host that is not active",
      [],
      [{ machine_id: id2, hostname: "web-02" }],
      [[id2, "web-02"]],
    ],
    [
      "the agent wins over its admission record",
      [{ machine_id: id1, hostname: "web-01" }],
      [{ machine_id: id1, hostname: "old-name" }],
      [[id1, "web-01"]],
    ],
    [
      "an agent with no machine ID is not in the map",
      [{ hostname: "web-03" }],
      [],
      [],
    ],
  ])("%s", (_, agents, admissions, want) => {
    expect([...hostnameMap(agents, admissions)]).toEqual(want);
  });
});

describe("hostnameOf", () => {
  const names = new Map([[id1, "web-01"]]);
  test.each<[string, string, string | undefined]>([
    ["a machine ID is its hostname", id1, "web-01"],
    [
      "a key that ends with one keeps its start",
      `accepted.${id1}`,
      "accepted.web-01",
    ],
    ["a key after a slash", `agents/${id1}`, "agents/web-01"],
    ["an ID that the map does not have", id2, undefined],
    ["a target that is no ID", "_all", undefined],
  ])("%s", (_, id, want) => {
    expect(hostnameOf(names, id)).toBe(want);
  });
});
