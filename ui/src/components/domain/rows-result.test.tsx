import {
  afterAll,
  beforeAll,
  describe,
  expect,
  setSystemTime,
  test,
} from "bun:test";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { GenericRowsResult } from "@/components/domain/rows-result";
import type { CatalogMethod } from "@/lib/catalog";
import { RowStatus } from "@/sdk/gen/schemas";
import { WithCatalog } from "@/test/with-catalog";
import cliRows from "@/test/gen/cli-rows.json";

const col = (name: string, label: string) => ({
  name,
  label,
  doc: label,
  kind: "value" as const,
});

// ping is an action: it changes nothing, and its rows have the packets and
// the round-trip times, which the CLI prints.
const ping: CatalogMethod = {
  name: "ping",
  kind: "action",
  doc: "Ping a host",
  http_method: "POST",
  path: "/api/node/{hostname}/connectivity/ping",
  permission: "connectivity:execute",
  platforms: ["debian"],
  runs_on: ["debian"],
  input: "PingInput { address* }",
  output: "PingResult { changed, packets_sent, packet_loss, avg_rtt }",
  fields: [],
  columns: [
    col("changed", "Changed"),
    col("packets_sent", "Packets sent"),
    col("packet_loss", "Packet loss"),
    col("avg_rtt", "Avg RTT"),
  ],
  calls: [],
  examples: [],
};

const show = (method: CatalogMethod, results: Record<string, unknown>[]) =>
  render(
    <MemoryRouter>
      <WithCatalog>
        <GenericRowsResult
          data={{ results }}
          def={method}
          noun={`connectivity ${method.name}`}
        />
      </WithCatalog>
    </MemoryRouter>,
  ).container.textContent ?? "";

describe("GenericRowsResult", () => {
  test("an action shows the fields of each host, not only changed", () => {
    const text = show(ping, [
      {
        hostname: "web-01",
        status: "ok",
        changed: false,
        packets_sent: 3,
        packet_loss: 0,
        avg_rtt: "1.2ms",
      },
    ]);
    expect(text).toContain("web-01");
    expect(text).toContain("unchanged");
    expect(text).toContain("packets sent:3");
    expect(text).toContain("avg rtt:1.2ms");
    // The host is a link to the page of its agent.
    expect(
      screen.getByRole("link", { name: "web-01" }).getAttribute("href"),
    ).toBe("/agents/web-01");
  });

  test("a write whose only field is changed has no row under its host", () => {
    const write: CatalogMethod = {
      ...ping,
      kind: "write",
      columns: [col("changed", "Changed")],
    };
    const { container } = render(
      <MemoryRouter>
        <WithCatalog>
          <GenericRowsResult
            data={{ results: [{ hostname: "web-01", changed: true }] }}
            def={write}
            noun="dns update"
          />
        </WithCatalog>
      </MemoryRouter>,
    );
    expect(container.textContent).toContain("web-01changed");
    expect(container.querySelectorAll(".pl-9").length).toBe(0);
  });

  test("a write shows each package that it changed, with its versions", () => {
    const write: CatalogMethod = {
      ...ping,
      kind: "write",
      columns: [
        col("name", "Name"),
        col("changed", "Changed"),
        {
          ...col("packages", "Packages"),
          kind: "list",
          columns: [
            col("name", "Name"),
            col("architecture", "Architecture"),
            col("old_version", "Old version"),
            col("new_version", "New version"),
          ],
        },
      ],
    };
    const text = show(write, [
      {
        hostname: "web-01",
        status: "ok",
        changed: true,
        name: "tree",
        packages: [
          {
            name: "libc6",
            architecture: "amd64",
            old_version: "2.39-0ubuntu8",
            new_version: "2.39-0ubuntu8.1",
          },
          { name: "tree", architecture: "amd64", new_version: "2.1.1-2" },
        ],
      },
    ]);
    expect(text).toContain("libc6");
    expect(text).toContain("old version:2.39-0ubuntu8");
    expect(text).toContain("new version:2.39-0ubuntu8.1");
    expect(text).toContain("new version:2.1.1-2");
  });

  test("a host where a read found no item is not found, not failed", () => {
    const { container } = render(
      <MemoryRouter>
        <WithCatalog>
          <GenericRowsResult
            data={{
              results: [
                {
                  hostname: "web-01",
                  status: "not_found",
                  error: "no such unit",
                },
              ],
            }}
            def={{ ...ping, kind: "read", http_method: "GET" }}
            noun="service get"
          />
        </WithCatalog>
      </MemoryRouter>,
    );
    const text = container.textContent ?? "";
    expect(text).toContain("1 host: 1 not found");
    expect(text).toContain("web-01not found");
    expect(text).toContain("no such unit");
    expect(text).not.toContain("failed");
    expect(container.querySelector(".text-status-error")).toBeNull();
    expect(container.querySelector(".text-status-pending")).not.toBeNull();
  });

  test("a pending host is pending, with its text, and not failed", () => {
    const write: CatalogMethod = {
      ...ping,
      kind: "write",
      columns: [col("changed", "Changed")],
    };
    const { container } = render(
      <MemoryRouter>
        <WithCatalog>
          <GenericRowsResult
            data={{
              results: [
                {
                  hostname: "web-01",
                  status: "pending",
                  changed: true,
                  error: "pending: the rescue rolls the change back at 10:00",
                },
              ],
            }}
            def={write}
            noun="dns update"
          />
        </WithCatalog>
      </MemoryRouter>,
    );
    const text = container.textContent ?? "";
    expect(text).toContain("1 host: 1 pending");
    expect(text).toContain("web-01pending");
    expect(text).toContain("the rescue rolls the change back");
    expect(text).not.toContain("failed");
    expect(container.querySelector(".text-status-error")).toBeNull();
    expect(container.querySelector(".text-status-pending")).not.toBeNull();
  });

  test("a host that cut its list has the line of the CLI under its rows", () => {
    const list: CatalogMethod = {
      ...ping,
      name: "list",
      kind: "read",
      http_method: "GET",
      fields: [
        {
          name: "match",
          in: "query",
          kind: "string",
          required: false,
          doc: "",
        },
        {
          name: "limit",
          in: "query",
          kind: "number",
          required: false,
          doc: "",
        },
      ],
      columns: [col("name", "Name")],
    };
    const { container } = render(
      <MemoryRouter>
        <WithCatalog>
          <GenericRowsResult
            data={{
              results: [
                {
                  hostname: "web-01",
                  status: "ok",
                  name: "nginx",
                  truncated: true,
                },
                { hostname: "web-02", status: "ok", name: "nginx" },
              ],
            }}
            def={list}
            noun="package list"
          />
        </WithCatalog>
      </MemoryRouter>,
    );
    const cut = container.querySelectorAll("[data-truncated]");
    expect(cut.length).toBe(1);
    expect(cut[0].closest("[data-host]")?.getAttribute("data-host")).toBe(
      "web-01",
    );
    expect(cut[0].textContent).toBe(
      "truncated it has more items: give a --match, or a --limit up to 1000",
    );
    expect(cut[0].querySelector(".text-status-pending")?.textContent).toBe(
      "truncated",
    );
  });
});

// The rows that the CLI prints for the response of the fleet to each
// example of each method of a behavior: ui/gen writes them, and
// go-generate-check fails when they are stale.

interface CLIMethod {
  behavior: string;
  name: string;
  kind: CatalogMethod["kind"];
  http_method: string;
  columns: CatalogMethod["columns"];
  examples: {
    doc: string;
    response: Record<string, unknown>;
    headers: string[];
    rows: string[][];
    errors: { hostname: string; status: string; message: string }[];
  }[];
}

// The words of a cell, in order: a cell of the CLI puts the values of an
// object on one line, and names the items of a list.
const words = (cell: string) => cell.split(/[\s,]+/).filter(Boolean);

// inOrder is whether each word is in text, each after the one before it.
const inOrder = (want: string[], text: string) => {
  let at = 0;
  for (const w of want) {
    const i = text.indexOf(w, at);
    if (i < 0) return false;
    at = i + w.length;
  }
  return true;
};

// The pairs of a row of the UI: the value of each label.
const pairsOf = (row: Element) => {
  const pairs: Record<string, string> = {};
  for (const kv of row.children) {
    const [label, value] = [...kv.children];
    if (kv.children.length === 2 && label.textContent?.endsWith(":")) {
      pairs[label.textContent.slice(0, -1)] = value.textContent ?? "";
    }
  }
  return pairs;
};

describe("GenericRowsResult and the CLI", () => {
  // The CLI prints a time in UTC there, and an age from its now, so the UI
  // does here, and only here.
  const tz = process.env.TZ;
  beforeAll(() => {
    process.env.TZ = "UTC";
    setSystemTime(new Date(cliRows.now));
  });
  afterAll(() => {
    if (tz === undefined) delete process.env.TZ;
    else process.env.TZ = tz;
    setSystemTime();
  });
  for (const m of cliRows.methods as unknown as CLIMethod[]) {
    const def: CatalogMethod = {
      ...ping,
      name: m.name,
      kind: m.kind,
      http_method: m.http_method,
      columns: m.columns,
    };
    const shown = m.columns.filter((c) => c.name !== "changed");
    for (const ex of m.examples) {
      // A value or a list of values is the text of the CLI's cell. An object
      // and a list of objects are a layout: the UI labels the fields of an
      // object, and gives each item of a list its own line. Thus each word
      // of the CLI's cell is in the UI's field or row, in order.
      test(`${m.behavior} ${m.name}: ${ex.doc}`, () => {
        const { container } = render(
          <MemoryRouter>
            <WithCatalog>
              <GenericRowsResult data={ex.response} def={def} noun={m.name} />
            </WithCatalog>
          </MemoryRouter>,
        );
        // A cell is read by its place: the CLI's headers are its columns.
        expect(ex.headers).toEqual([
          "HOSTNAME",
          "STATUS",
          ...shown.map((c) => c.label.toUpperCase()),
        ]);
        const hosts = new Set([
          ...ex.rows.map((r) => r[0]),
          ...ex.errors.map((e) => e.hostname),
        ]);
        expect(
          [...container.querySelectorAll("[data-host]")]
            .map((h) => h.getAttribute("data-host") ?? "")
            .sort(),
        ).toEqual([...hosts].sort());
        for (const e of ex.errors) {
          const host = container.querySelector(`[data-host="${e.hostname}"]`);
          const text = host?.textContent ?? "";
          expect(text).toContain(e.status === "err" ? "failed" : e.status);
          expect(text).toContain(e.message);
        }
        for (const hostname of new Set(ex.rows.map((r) => r[0]))) {
          const host = container.querySelector(`[data-host="${hostname}"]`)!;
          const cli = ex.rows.filter((r) => r[0] === hostname);
          // The CLI's status of the host is changed or ok. The header of an
          // ok host says unchanged, or counts its rows.
          const detail = (host.firstElementChild?.textContent ?? "").slice(
            hostname.length,
          );
          expect(detail === "changed").toBe(
            cli.some((r) => r[1] === "changed"),
          );
          expect(Object.values(RowStatus)).not.toContain(detail);
          // A row with no field is only its host's header in the UI.
          const want = cli.filter((r) => r.slice(2).some((c) => c !== ""));
          const rows = [...host.querySelectorAll(".pl-9")];
          expect(rows.length).toBe(want.length);
          want.forEach((r, i) => {
            const pairs = pairsOf(rows[i]);
            shown.forEach((c, j) => {
              const cell = r[j + 2];
              const label = c.label.toLowerCase();
              if (c.kind === "list") {
                expect(inOrder(words(cell), rows[i].textContent ?? "")).toBe(
                  true,
                );
              } else if (c.kind === "object") {
                expect(inOrder(words(cell), pairs[label] ?? "")).toBe(true);
              } else {
                expect({ [label]: pairs[label] ?? "" }).toEqual({
                  [label]: cell,
                });
              }
            });
          });
        }
      });
    }
  }
});
