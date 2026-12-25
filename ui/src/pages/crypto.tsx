import { useState } from "react";
import { useSearchParams } from "react-router-dom";
import { ListPage } from "@/components/layout/list-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { DataTable } from "@/components/ui/data-table";
import { SectionLabel } from "@/components/ui/section-label";
import { StatusBadge } from "@/components/ui/status-badge";
import { useAuth } from "@/hooks/use-auth";
import { useHealth } from "@/hooks/use-health";
import { processLabel } from "@/lib/reconciler";
import type {
  ComponentEntry,
  CryptoAlgorithm,
  CryptoReport,
  FIPSMode,
} from "@/sdk/gen/schemas";

/** A process of the fleet with its crypto report. */
interface Process {
  type: string;
  hostname: string;
  mode?: FIPSMode;
  approved?: boolean;
  crypto: CryptoReport;
}

/** One use of crypto, as the API judges it, and where it runs. */
interface Use extends CryptoAlgorithm {
  where: Process[];
}

/** The filter of a process: in FIPS mode, or not. */
const fipsOf = (p: Process) => (p.mode === "off" ? "off" : "on");

/** The tone of a use: not approved, refused in only mode, or approved. */
const toneOfUse = (u: CryptoAlgorithm) =>
  !u.approved ? "error" : !u.only_mode ? "paused" : "ready";

/**
 * usesOf puts the same use of each process in one row: the same name,
 * algorithm, standard and verdict, which the API gives.
 */
function usesOf(processes: Process[]): Use[] {
  const uses = new Map<string, Use>();
  for (const p of processes) {
    for (const a of p.crypto.algorithms ?? []) {
      const key = [a.name, a.algorithm, a.standard, a.verdict].join("\n");
      const u = uses.get(key) ?? { ...a, where: [] };
      u.where.push(p);
      uses.set(key, u);
    }
  }
  const rank = { error: 0, paused: 1, ready: 2 };
  return [...uses.values()].sort(
    (a, b) => rank[toneOfUse(a)] - rank[toneOfUse(b)],
  );
}

/** Where a use runs, short: the controller and NATS by name, the agents counted. */
function whereOf(where: Process[]): string {
  const agents = where.filter((p) => p.type === "agent").length;
  return [
    ...where
      .filter((p) => p.type !== "agent")
      .map((p) => `${processLabel(p.type)} on ${p.hostname}`),
    ...(agents ? [`${agents} ${agents === 1 ? "agent" : "agents"}`] : []),
  ].join(", ");
}

/**
 * The version of the Go Cryptographic Module in words: "latest" is the
 * module of the toolchain, not a frozen version: "toolchain module (not frozen)".
 */
function moduleWords(module: string): string {
  return module === "latest" ? "toolchain module (not frozen)" : module;
}

/**
 * The modules of the fleet for the line under the title: "Go Cryptographic
 * Module v1.26.0" for a frozen one, "Go Cryptographic Module: the
 * toolchain's, not frozen" for the module of the toolchain.
 */
function moduleLine(modules: string[]): string {
  const frozen = modules.filter((m) => m !== "latest");
  const toolchain = modules.includes("latest");
  if (frozen.length === 0) {
    return "Go Cryptographic Module: the toolchain's, not frozen";
  }
  return `Go Cryptographic Module ${frozen.join(", ")}${toolchain ? ", and the toolchain's, not frozen" : ""}`;
}

/** What the page means, in four short parts, from specs crypto.md. */
const about: [string, string][] = [
  [
    "What FIPS 140-3 means here",
    "Each process of osapi does its crypto in the Go Cryptographic Module. GODEBUG=fips140 sets the mode of a process when it starts: off, on or only. Thus the mode is a setting of each process, not of the fleet. The osapi build links the module v1.26.0, which the Go toolchain lists as in process.",
  ],
  [
    "What makes osapi compliant",
    "A process is in FIPS 140-3 mode with approved algorithms when its mode is on or only and each of its uses of crypto is approved. Each process reports its mode and each use in its heartbeat. The tables below list them, and a gap tells what keeps a process out of the mode.",
  ],
  [
    "How the data is protected, NATS as the transport",
    "osapi seals each secret to its agent, and signs each job, registration and request of admission itself, before NATS carries it. NATS runs inside the osapi binary, so its TLS uses the same module. The JetStream store can also encrypt its files, but no secret depends on that encryption. It works in mode on, not in mode only.",
  ],
  [
    "Post-quantum, today and next",
    "Each key that seals or signs is a hybrid: HPKE with ML-KEM-768 (FIPS 203) and P-256 seals each secret, and Ed25519 with ML-DSA-65 (FIPS 204) signs. TLS between osapi processes uses the key exchange SecP256r1MLKEM768. A hybrid holds while one of its two parts holds. Each key starts with the ID of its suite, the crypto.suite setting, so a new suite is a change of the setting and a rotation of the keys.",
  ],
];

/** About is the four parts, in one compact card that Show details opens. */
function About() {
  return (
    <Card className="mb-4 grid gap-4 px-4 py-3 md:grid-cols-2">
      {about.map(([title, text]) => (
        <div key={title}>
          <h2 className="text-body font-semibold text-text">{title}</h2>
          <p className="mt-1 text-body text-text-muted">{text}</p>
        </div>
      ))}
    </Card>
  );
}

// The order of the groups, as Reconcilers has them by process.
const kinds = ["controller", "nats", "agent"];

/**
 * Crypto is one place that says whether osapi uses approved algorithms in
 * FIPS 140-3 mode, and why not: each process with its mode, in groups by
 * kind, then each use of crypto from the crypto report of each process.
 */
export function Crypto() {
  const { canCall } = useAuth();
  const { data: health, error, loading, refresh } = useHealth();
  const [params] = useSearchParams();
  const [details, setDetails] = useState(false);

  if (!canCall("GetHealthStatus")) {
    return <PermissionDenied title="Crypto" what="the health of the fleet" />;
  }

  const all: Process[] = (health?.registry ?? [])
    .filter((e): e is ComponentEntry & { crypto: CryptoReport } => !!e.crypto)
    .map((e) => ({
      type: e.type ?? "",
      hostname: e.hostname ?? "",
      mode: e.fips_mode,
      approved: e.fips_approved,
      crypto: e.crypto,
    }));
  const filter = params.get("status");
  // In groups by kind; in a group, a process not in FIPS mode first.
  const rows = all
    .filter((p) => !filter || fipsOf(p) === filter)
    .sort(
      (a, b) =>
        kinds.indexOf(a.type) - kinds.indexOf(b.type) ||
        Number(a.mode !== "off") - Number(b.mode !== "off") ||
        a.hostname.localeCompare(b.hostname),
    );
  const count = (f: string) => all.filter((p) => fipsOf(p) === f).length;
  const approved = all.filter((p) => p.approved).length;
  const inGroup = (t: string) => rows.filter((p) => p.type === t).length;
  const modules = [...new Set(all.map((p) => p.crypto.module))];
  const uses = usesOf(all);

  return (
    <ListPage<Process>
      title="Crypto"
      description={[
        `${approved} of ${all.length} processes use approved algorithms in FIPS mode`,
        modules.length > 0 && moduleLine(modules),
      ]
        .filter(Boolean)
        .join(" · ")}
      actions={
        <Button
          variant="ghost"
          size="sm"
          className="border border-border"
          aria-expanded={details}
          onClick={() => setDetails(!details)}
        >
          {details ? "Hide details" : "Show details"}
        </Button>
      }
      notice={details && <About />}
      filter={{
        options: [
          { value: "on", label: "In FIPS mode", count: count("on") },
          { value: "off", label: "Not in FIPS mode", count: count("off") },
        ],
        total: all.length,
      }}
      loading={loading}
      error={error}
      onRetry={refresh}
      rows={rows}
      getRowKey={(p) => `${p.type}/${p.hostname}`}
      status={(p) => (p.approved ? "ready" : "paused")}
      statusLabel={(p) => `FIPS ${p.mode}`}
      nameHeader="Host"
      name={(p) => p.hostname}
      to={(p) =>
        p.type === "agent"
          ? `/agents/${encodeURIComponent(p.hostname)}`
          : undefined
      }
      group={(p) => `${processLabel(p.type)} · ${inGroup(p.type)}`}
      empty="No process sent a crypto report."
      columns={[
        { header: "Module", cell: (p) => moduleWords(p.crypto.module) },
        { header: "Go", cell: (p) => p.crypto.go },
        {
          header: "Why not in FIPS mode",
          cell: (p) =>
            p.crypto.gaps?.length ? (
              <ul className="list-disc pl-4 text-text-muted">
                {p.crypto.gaps.map((g) => (
                  <li key={g}>{g}</li>
                ))}
              </ul>
            ) : (
              <span className="text-text-muted">-</span>
            ),
        },
      ]}
    >
      <section className="mt-6">
        <SectionLabel>Uses</SectionLabel>
        <DataTable<Use>
          rows={uses}
          getRowKey={(u) =>
            [u.name, u.algorithm, u.standard, u.verdict].join("\n")
          }
          empty="No process sent a crypto report."
          columns={[
            {
              header: "Status",
              cell: (u) => (
                <StatusBadge
                  status={toneOfUse(u)}
                  label={u.verdict}
                  title={u.reason}
                />
              ),
            },
            {
              header: "What it protects",
              cell: (u) => <span className="font-semibold">{u.name}</span>,
            },
            { header: "Algorithm", cell: (u) => u.algorithm },
            { header: "Standard", cell: (u) => u.standard ?? "-" },
            { header: "Where", cell: (u) => whereOf(u.where) },
          ]}
        />
      </section>
    </ListPage>
  );
}
