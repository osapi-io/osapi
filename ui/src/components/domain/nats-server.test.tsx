import { describe, expect, test } from "bun:test";
import { render } from "@testing-library/react";
import { NATSServer } from "@/components/domain/nats-server";
import type { NATSConnection } from "@/sdk/gen/schemas";

const connection: NATSConnection = {
  configured: ["tls://nats.example.com:4222"],
  url: "tls://nats.example.com:4222",
  server_name: "nats-1",
  server_id: "NAIW73FSLTWVL7QVSBFSL3JY6R5FOOLCAB2ZLOATNGI2BEGHKZAFB267",
  addr: "192.0.2.10:4222",
  version: "2.11.4",
};

const show = (c: NATSConnection) =>
  render(<NATSServer connection={c} />).container.querySelector("span");

describe("NATSServer", () => {
  test("shows the name and the address of the server", () => {
    expect(show(connection)?.textContent).toBe("nats-1 · 192.0.2.10:4222");
  });

  test("its title has the configured URLs and the ID, with no known server or reconnect", () => {
    expect(show(connection)?.getAttribute("title")).toBe(
      "Configured: tls://nats.example.com:4222\n" +
        "Server ID: NAIW73FSLTWVL7QVSBFSL3JY6R5FOOLCAB2ZLOATNGI2BEGHKZAFB267",
    );
  });

  test("its title has the known servers and the time of the last reconnect", () => {
    const title = show({
      ...connection,
      known: ["nats://192.0.2.11:4222", "nats://192.0.2.12:4222"],
      reconnected_at: "2026-01-15T09:59:30Z",
    })?.getAttribute("title");
    expect(title).toContain(
      "Known: nats://192.0.2.11:4222, nats://192.0.2.12:4222",
    );
    expect(title).toContain("Reconnected: 2026-01-15");
  });

  test("shows the URL when the server has no name and no address", () => {
    const span = show({ url: "nats://localhost:4222" });
    expect(span?.textContent).toBe("nats://localhost:4222");
    expect(span?.getAttribute("title")).toBeNull();
  });
});
