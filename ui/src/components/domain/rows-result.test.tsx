import { describe, expect, test } from "bun:test";
import { render } from "@testing-library/react";
import { GenericRowsResult } from "@/components/domain/rows-result";
import type { CatalogMethod } from "@/lib/catalog";
import { WithCatalog } from "@/test/with-catalog";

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
    <WithCatalog>
      <GenericRowsResult
        data={{ results }}
        def={method}
        noun={`connectivity ${method.name}`}
      />
    </WithCatalog>,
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
  });

  test("a write whose only field is changed has no row under its host", () => {
    const write: CatalogMethod = {
      ...ping,
      kind: "write",
      columns: [col("changed", "Changed")],
    };
    const { container } = render(
      <WithCatalog>
        <GenericRowsResult
          data={{ results: [{ hostname: "web-01", changed: true }] }}
          def={write}
          noun="dns update"
        />
      </WithCatalog>,
    );
    expect(container.textContent).toContain("changed");
    expect(container.querySelectorAll(".pl-9").length).toBe(0);
  });

  test("a pending host is pending, with its text, and not failed", () => {
    const write: CatalogMethod = {
      ...ping,
      kind: "write",
      columns: [col("changed", "Changed")],
    };
    const { container } = render(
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
      </WithCatalog>,
    );
    const text = container.textContent ?? "";
    expect(text).toContain("1 host: 1 pending");
    expect(text).toContain("web-01pending");
    expect(text).toContain("the rescue rolls the change back");
    expect(text).not.toContain("failed");
    expect(container.querySelector(".text-status-error")).toBeNull();
    expect(container.querySelector(".text-status-pending")).not.toBeNull();
  });
});
