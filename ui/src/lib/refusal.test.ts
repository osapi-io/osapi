import { describe, expect, test } from "bun:test";
import { splitRefusal } from "@/lib/refusal";

describe("splitRefusal", () => {
  const held =
    "the name is held by a different admitted machine: web-01 is a name of machine m-2; use a different name";

  test("no error is no message", () => {
    expect(splitRefusal(undefined, ["name"])).toEqual({ fields: {} });
  });

  test("a message goes to its field, with each part of its text", () => {
    expect(
      splitRefusal(
        `Body.name: ${held} (rule free_hostname) (invalid_request)`,
        ["name"],
      ),
    ).toEqual({ fields: { name: held }, rest: undefined });
  });

  test("a message of the target stays with the step", () => {
    expect(
      splitRefusal(
        `hostname: target agent "x" not found (rule valid_target); Body.name: ${held} (rule free_hostname) (invalid_request)`,
        ["name"],
      ),
    ).toEqual({
      fields: { name: held },
      rest: 'hostname: target agent "x" not found (rule valid_target) (invalid_request)',
    });
  });

  test("the items of a list are messages of the list", () => {
    expect(
      splitRefusal(
        "Body.servers[0]: is bad (rule ip); Body.servers[2]: is worse (rule ip)",
        ["servers"],
      ),
    ).toEqual({ fields: { servers: "is bad; is worse" }, rest: undefined });
  });

  test("an error that names no field stays whole", () => {
    const error = "the job store is full (unavailable)";
    expect(splitRefusal(error, ["name"])).toEqual({ fields: {}, rest: error });
  });
});
