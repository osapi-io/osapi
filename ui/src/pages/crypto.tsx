import { Fragment, useState, type ReactNode } from "react";
import { useSearchParams } from "react-router-dom";
import { ListPage } from "@/components/layout/list-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { DataTable } from "@/components/ui/data-table";
import { SectionLabel } from "@/components/ui/section-label";
import { StatusBadge } from "@/components/ui/status-badge";
import { TextLink } from "@/components/ui/text-link";
import { useAuth } from "@/hooks/use-auth";
import { useStatus } from "@/hooks/use-status";
import { useTLS } from "@/hooks/use-tls";
import { processLabel, processPage } from "@/lib/reconciler";
import {
  ComponentType,
  type CryptoAlgorithm,
  type PKITLSSection,
} from "@/sdk/gen/schemas";

/** A process of the fleet: its section of pki tls. */
type Process = PKITLSSection;

/** One use of crypto, as the API judges it, and where it runs. */
interface Use extends CryptoAlgorithm {
  where: Process[];
}

/**
 * The filter of a process: approved in FIPS mode, or not, as fips_approved
 * says, so a process in mode on with a listener that is not approved is not.
 */
const fipsOf = (p: Process) => (p.fips_approved ? "approved" : "not_approved");

/**
 * usesOf puts the same use of each process in one row: the same name,
 * algorithm, standard and verdict, which the API gives. The uses in the red
 * tone of their verdict are first, then the amber, then the rest.
 */
function usesOf(
  processes: Process[],
  variant: (verdict: string) => string,
): Use[] {
  const uses = new Map<string, Use>();
  for (const p of processes) {
    for (const a of p.algorithms ?? []) {
      const key = [a.name, a.algorithm, a.standard, a.verdict].join("\n");
      const u = uses.get(key) ?? { ...a, where: [] };
      u.where.push(p);
      uses.set(key, u);
    }
  }
  const rank: Record<string, number> = { error: 0, pending: 1 };
  const of = (u: Use) => rank[variant(u.verdict)] ?? 2;
  return [...uses.values()].sort((a, b) => of(a) - of(b));
}

/**
 * Where a use runs, short: the controller and NATS by name, each a link to
 * its page, the agents counted.
 */
function whereOf(where: Process[]): ReactNode {
  const agents = where.filter((p) => p.component === "agent").length;
  const parts: ReactNode[] = [
    ...where
      .filter((p) => p.component !== "agent")
      .map((p) => {
        const words = `${processLabel(p.component)} on ${p.hostname}`;
        const to = processPage(p.component, p.hostname);
        return to ? <TextLink to={to}>{words}</TextLink> : words;
      }),
    ...(agents ? [`${agents} ${agents === 1 ? "agent" : "agents"}`] : []),
  ];
  return parts.map((part, i) => (
    <Fragment key={i}>
      {i > 0 && ", "}
      {part}
    </Fragment>
  ));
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

/**
 * What the page means, in four short parts, from specs crypto.md, with the
 * modules that the processes report.
 */
const about = (modules: string[]): [string, string][] => [
  [
    "What FIPS 140-3 means here",
    "Each process of osapi does its crypto in the Go Cryptographic Module. GODEBUG=fips140 sets the mode of a process when it starts: off, on or only. Thus the mode is a setting of each process, not of the fleet." +
      (modules.length > 0
        ? ` The processes link the ${moduleLine(modules)}.`
        : ""),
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
function About({ modules }: { modules: string[] }) {
  return (
    <Card className="mb-4 grid gap-4 px-4 py-3 md:grid-cols-2">
      {about(modules).map(([title, text]) => (
        <div key={title}>
          <h2 className="text-body font-semibold text-text">{title}</h2>
          <p className="mt-1 text-body text-text-muted">{text}</p>
        </div>
      ))}
    </Card>
  );
}

// The order of the groups, as Reconcilers has them by process.
const kinds: string[] = Object.values(ComponentType);

/**
 * Crypto is one place that says whether osapi uses approved algorithms in
 * FIPS 140-3 mode, and why not: each process with its mode, in groups by
 * kind, then each use of crypto, from the sections of pki tls list, which
 * osapi client pki tls list prints.
 */
export function Crypto() {
  const { canCall } = useAuth();
  const { sections, error, loading, refresh } = useTLS();
  const [params] = useSearchParams();
  const [details, setDetails] = useState(false);
  const statusColor = useStatus();

  if (!canCall("ListPKITLS")) {
    return <PermissionDenied title="Crypto" what="the TLS of each component" />;
  }

  // A process that reports no crypto has no FIPS mode.
  const all = sections.filter((s) => s.fips_mode);
  const filter = params.get("status");
  // In groups by kind; in a group, a process not approved first.
  const rows = all
    .filter((p) => !filter || fipsOf(p) === filter)
    .sort(
      (a, b) =>
        kinds.indexOf(a.component) - kinds.indexOf(b.component) ||
        Number(!!a.fips_approved) - Number(!!b.fips_approved) ||
        a.hostname.localeCompare(b.hostname),
    );
  const count = (f: string) => all.filter((p) => fipsOf(p) === f).length;
  const approved = count("approved");
  const inGroup = (t: string) => rows.filter((p) => p.component === t).length;
  const modules = [
    ...new Set(all.map((p) => p.module).filter((m) => m !== undefined)),
  ];
  const uses = usesOf(all, statusColor.variant);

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
      notice={details && <About modules={modules} />}
      filter={{
        options: [
          {
            value: "approved",
            label: "Approved in FIPS mode",
            count: approved,
          },
          {
            value: "not_approved",
            label: "Not approved in FIPS mode",
            count: count("not_approved"),
          },
        ],
        total: all.length,
      }}
      loading={loading}
      error={error}
      onRetry={refresh}
      rows={rows}
      getRowKey={(p) => `${p.component}/${p.hostname}`}
      status={(p) => (p.fips_approved ? "ready" : "paused")}
      statusLabel={(p) => `FIPS ${p.fips_mode}`}
      nameHeader="Host"
      name={(p) => p.hostname}
      to={(p) => processPage(p.component, p.hostname)}
      group={(p) => `${processLabel(p.component)} · ${inGroup(p.component)}`}
      empty="No process sent a crypto report."
      columns={[
        { header: "Module", cell: (p) => p.module && moduleWords(p.module) },
        { header: "Go", cell: (p) => p.go },
        {
          header: "Why not in FIPS mode",
          cell: (p) =>
            p.reasons?.length ? (
              <ul className="list-disc pl-4 text-text-muted">
                {p.reasons.map((g) => (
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
                  status={u.verdict}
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
