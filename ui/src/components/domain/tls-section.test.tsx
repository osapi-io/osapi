import { describe, expect, test } from "bun:test";
import { fireEvent, render, screen } from "@testing-library/react";
import { TLSSection, TLSSummary } from "@/components/domain/tls-section";
import { formatTime } from "@/lib/format";
import type { PKITLSSection } from "@/sdk/gen/schemas";

const nats: PKITLSSection = {
  component: "nats",
  hostname: "hub",
  summary: "FIPS off · cert 12d",
  fips: "off",
  fips_approved: false,
  expiry: "soon",
  days_left: 12,
  reasons: [
    "FIPS 140-3 mode is off: GODEBUG=fips140=off of the process turns it off; remove it",
    "FIPS 140-3 only mode refuses JetStream store: nats-server picks its own GCM nonce (osapi#1549)",
  ],
  certificates: [
    {
      name: "nats",
      state: "ok",
      subject: "CN=hub",
      names: ["hub.lab", "192.0.2.1"],
      issuer: "CN=osapi CA",
      source: "self-signed",
      not_before: "2026-01-01T00:00:00Z",
      expires: "2026-12-09T00:00:00Z",
      days_left: 12,
      expiry: "soon",
      key: "ECDSA P-256",
      fips_approved: true,
    },
  ],
  listeners: [
    {
      name: "nats",
      tls: true,
      min_version: "TLS 1.2",
      suites: ["TLS_AES_128_GCM_SHA256"],
      groups: ["CurveP256"],
      approved: true,
    },
  ],
  go: "go1.27.3",
  module: "v1.0.0",
  algorithms: [
    {
      name: "JetStream store",
      algorithm: "AES-256-GCM (nats-server)",
      approved: true,
      only_mode: false,
      reason: "osapi#1549",
      verdict: "approved in FIPS mode but refused in only mode",
    },
  ],
};

describe("TLSSummary", () => {
  const summary = () => screen.getByTitle("Show the TLS of this component");

  test("a certificate that expires soon is pending, and the summary opens the section", () => {
    render(<TLSSummary section={nats} />);
    // The FIPS line beside it has the mode, so the summary has the cert.
    expect(summary().textContent).toBe("cert 12d");
    expect(summary().className).toContain("text-status-pending");
    expect(screen.queryByText("Certificates")).toBeNull();
    fireEvent.click(summary());
    expect(
      screen.getByRole("dialog", { name: "TLS of the nats on hub" }),
    ).toBeDefined();
    expect(screen.getByText("Certificates")).toBeDefined();
  });

  test("it is 12px, with an icon in place of a dotted underline", () => {
    render(<TLSSummary section={nats} />);
    expect(summary().className).toContain("text-small");
    expect(summary().className).not.toContain("decoration-dotted");
    expect(summary().querySelector("svg")).toBeTruthy();
  });

  // The summary is the FIPS line alone: the words are of expiry and days_left.
  test.each<[PKITLSSection["expiry"], number | null, string, string]>([
    ["ok", 62, "cert 62d", "text-text-muted"],
    ["soon", 12, "cert 12d", "text-status-pending"],
    ["expired", -1, "cert expired", "text-status-error"],
    ["unknown", null, "no certificate", "text-text-muted"],
  ])(
    "a certificate with expiry %s and days_left %p is %s",
    (expiry, days, words, tone) => {
      render(
        <TLSSummary
          section={{ ...nats, summary: "FIPS off", expiry, days_left: days }}
        />,
      );
      expect(summary().textContent).toBe(words);
      expect(summary().className).toContain(tone);
    },
  );
});

describe("TLSSection", () => {
  test("it shows the reasons, the certificate, the listener and the algorithms", () => {
    render(<TLSSection section={nats} />);
    expect(screen.getByText(/refuses JetStream store/)).toBeDefined();
    expect(screen.getByText("hub.lab, 192.0.2.1")).toBeDefined();
    expect(screen.getByText("CN=osapi CA")).toBeDefined();
    expect(
      screen.getByText(
        `${formatTime("2026-01-01T00:00:00Z")} to ${formatTime("2026-12-09T00:00:00Z")}`,
      ),
    ).toBeDefined();
    expect(screen.getByText("12d").className).toContain("text-status-pending");
    expect(screen.getByText("TLS_AES_128_GCM_SHA256")).toBeDefined();
    expect(
      screen.getByText("Go go1.27.3, Go Cryptographic Module v1.0.0"),
    ).toBeDefined();
  });

  test("with nothing to say, each part says so", () => {
    render(
      <TLSSection
        section={{
          component: "agent",
          hostname: "web-01",
          summary: "FIPS unknown",
          fips: "",
          fips_approved: null,
          expiry: "unknown",
          days_left: null,
        }}
      />,
    );
    expect(screen.getByText("Mode: not reported")).toBeDefined();
    expect(
      screen.getByText("Each listener and each algorithm is approved."),
    ).toBeDefined();
    expect(
      screen.getByText("The component serves no certificate that it reports."),
    ).toBeDefined();
  });
});
