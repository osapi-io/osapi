import { useEffect, useState, type ReactNode } from "react";
import { Link, useLocation } from "react-router-dom";
import { ArrowRight } from "lucide-react";
import {
  AgentState,
  ComponentType,
  Expiry,
  type AgentInfo,
  type Attention,
  type ComponentEntry,
} from "@/sdk/gen/schemas";
import { useVimScroll } from "@/hooks/use-vim-scroll";
import { ContentArea } from "@/components/layout/content-area";
import { AgentGrid } from "@/components/domain/agent-card";
import { ComponentRow } from "@/components/domain/component-row";
import { NATSServer } from "@/components/domain/nats-server";
import { RegistryHeader } from "@/components/domain/registry-header";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { ErrorBanner } from "@/components/ui/error-banner";
import { HealthDot } from "@/components/ui/health-dot";
import { KVList } from "@/components/ui/kv-list";
import { PageHeader } from "@/components/ui/page-header";
import { SectionLabel } from "@/components/ui/section-label";
import { Spinner } from "@/components/ui/spinner";
import { StatCard } from "@/components/ui/stat-card";
import { TextLink } from "@/components/ui/text-link";
import { useAgents } from "@/hooks/use-agents";
import { useAuth } from "@/hooks/use-auth";
import { useCerts } from "@/hooks/use-certs";
import { useHealth } from "@/hooks/use-health";
import { usePendingAdmissions } from "@/hooks/use-pending-admissions";
import { useReconcilerCounts } from "@/hooks/use-reconciler-counts";
import { useTLS } from "@/hooks/use-tls";
import { certSummary } from "@/lib/certs";
import { cn } from "@/lib/cn";
import { formatBytes, formatUptime, shortVersion } from "@/lib/format";
import { controllerRows, subRows } from "@/lib/registry";

const plural = (n: number, one: string, many: string) =>
  `${n} ${n === 1 ? one : many}`;

type Tone = "ok" | "warn" | "error";
const rank: Record<Tone, number> = { error: 0, warn: 1, ok: 2 };
/** The HealthDot color of a tone of the API: ok, warn or err. */
const dotOf = (tone?: string): Tone =>
  tone === "err" ? "error" : tone === "warn" ? "warn" : "ok";

/** The page of the thing of a line of Needs attention. */
function pageOf(a: Attention, controllerPage?: string): string {
  const host = encodeURIComponent(a.hostname ?? "");
  switch (a.kind) {
    case "check":
      return a.name === "reconcilers"
        ? "/reconcilers"
        : (controllerPage ?? "#controller");
    case "cert":
      return a.hostname && a.name
        ? `/certificates/${host}/${encodeURIComponent(a.name)}`
        : "/certificates";
    case ComponentType.controller:
      return `/controller/${host}`;
    case ComponentType.nats:
      return `/nats/${host}`;
    default:
      return `/agents/${host}`;
  }
}
const toneText: Record<Tone, string> = {
  ok: "text-text-muted",
  warn: "text-status-pending",
  error: "text-status-error",
};

/** One thin row of the Health box, a link to what it sums up. */
interface HealthRow {
  key: string;
  tone: Tone;
  name: string;
  host?: string;
  /** The values at the right, such as "6/6 Ready", none of them cut. */
  values: ReactNode[];
  to: string;
}

function HealthLine({ row }: { row: HealthRow }) {
  return (
    // The name and the host are never cut: the values wrap, to a second
    // line when the row is narrow.
    <Link
      to={row.to}
      className="flex w-full flex-wrap items-center gap-x-2.5 gap-y-1 px-3 py-2.5 text-body text-text hover:bg-white/[0.04] focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-accent-light"
    >
      <HealthDot status={row.tone} />
      <b className="whitespace-nowrap font-semibold">{row.name}</b>
      {row.host && (
        <span className="whitespace-nowrap text-text-muted">{row.host}</span>
      )}
      <span className="ml-auto flex min-w-0 items-center gap-2.5">
        <span
          className={cn(
            "flex min-w-0 flex-wrap justify-end gap-x-1.5",
            toneText[row.tone],
          )}
        >
          {row.values.map((v, i) => (
            <span key={i} className="whitespace-nowrap">
              {i > 0 && "· "}
              {v}
            </span>
          ))}
        </span>
        <ArrowRight aria-hidden className="h-4 w-4 shrink-0 text-text-muted" />
      </span>
    </Link>
  );
}

/** A version, short, with the full one on hover, or in full with details. */
function version(v: string | undefined, details: boolean): ReactNode {
  if (!v) return null;
  return <span title={v}>{details ? v : shortVersion(v)}</span>;
}

/**
 * Dashboard answers "is anything wrong, and where?". Needs you has the
 * counts that wait for a person, when one is above 0; Health sums up each
 * part of the system in one thin row that links it; Needs attention has
 * the lines of the API, one for each problem. Then the Controller and NATS cards with each
 * of their parts, and the agent cards. Show details adds the storage and
 * the full versions.
 */
export function Dashboard() {
  useVimScroll();
  const { canCall } = useAuth();
  const {
    data: health,
    error: healthErr,
    loading: healthLoading,
    refresh: refreshHealth,
  } = useHealth();
  const {
    agents,
    error: agentErr,
    loading: agentLoading,
    refresh: refreshAgents,
  } = useAgents();
  const { certs } = useCerts();
  const tls = useTLS();
  const admissions = usePendingAdmissions();
  const reconcilers = useReconcilerCounts();
  const expiry = certSummary(certs);
  const seesReconcilers = canCall("GetReconcilers");
  const [details, setDetails] = useState(false);

  // The hosts that ask to join are on Admission.
  const fleet = agents.filter((a) => a.state !== AgentState.Pending);

  const loading = healthLoading || agentLoading;
  const error = healthErr || agentErr;
  const ready = !loading && Boolean(health);

  // A link of this page to a part of it links its id. The router does not
  // scroll to a hash, so the page does.
  const { hash, key } = useLocation();
  useEffect(() => {
    if (ready && hash) {
      document.getElementById(hash.slice(1))?.scrollIntoView?.();
    }
  }, [ready, hash, key]);

  const controllerEntry = health?.registry?.find(
    (r) => r.type === ComponentType.controller,
  );
  const natsEntry = health?.registry?.find(
    (r) => r.type === ComponentType.nats,
  );
  // The page of each process, when the registry names its host.
  const controllerPage =
    controllerEntry?.hostname &&
    `/controller/${encodeURIComponent(controllerEntry.hostname)}`;
  const natsPage =
    natsEntry?.hostname && `/nats/${encodeURIComponent(natsEntry.hostname)}`;
  const grouped = {
    controller: controllerRows(health, controllerEntry, seesReconcilers),
    nats: subRows(natsEntry),
  };

  // Needs attention is the list of the API, the worst first. The tone of
  // a Health row is the tone of the worst line of its things.
  const attention = health?.attention ?? [];
  const toneOf = (keep: (a: Attention) => boolean) =>
    dotOf(attention.find(keep)?.tone);

  // Needs you: the counts that wait for a person, each for a role that may
  // open its page. The line under the title is the one all-clear, so the
  // section is not drawn while each count is 0.
  const jobs = health?.jobs;
  const needs = [
    admissions !== null && {
      label: "Pending admission",
      to: "/admission?status=pending",
      n: admissions,
      detail: "ask to join",
      tone: "warn" as const,
    },
    jobs &&
      canCall("GetJobs") && {
        label: "Failed jobs",
        to: "/jobs?status=failed",
        n: jobs.failed,
        detail: `of ${jobs.total} jobs`,
        tone: "error" as const,
      },
    jobs &&
      canCall("ListDeadLetters") && {
        label: "Dead letters",
        to: "/jobs?view=deadletters",
        n: jobs.dlq,
        detail: "out of retries",
        tone: "error" as const,
      },
  ].filter((t) => !!t);

  // Health: one row for each part of the system, the ones that are not
  // fine first.
  const soonest = expiry.soonest;
  const agentTone = toneOf((a) => a.kind === ComponentType.agent);
  const processes = [controllerEntry, natsEntry, ...fleet].filter(
    (p): p is ComponentEntry | AgentInfo => Boolean(p?.fips_mode),
  );
  // fips_approved, as the Crypto page and the FIPS badge read it.
  const fipsApproved = processes.filter((p) => p.fips_approved).length;
  const healthRows: HealthRow[] = (
    [
      health &&
        controllerEntry && {
          key: "controller",
          // The checks are of the controller that answered.
          tone: toneOf(
            (a) =>
              a.kind === "check" ||
              (a.kind === ComponentType.controller &&
                a.hostname === controllerEntry.hostname),
          ),
          name: "Controller",
          host: controllerEntry.hostname,
          values: [
            controllerEntry.parts && `${controllerEntry.parts} parts`,
            `age ${formatUptime(health.uptime)}`,
            version(health.version, details),
            controllerEntry.fips_mode && `FIPS ${controllerEntry.fips_mode}`,
          ].filter(Boolean),
          to: controllerPage ?? "#controller",
        },
      health &&
        natsEntry && {
          key: "nats",
          tone: dotOf(natsEntry.health),
          name: "NATS",
          host: natsEntry.hostname,
          values: [
            natsEntry.parts && `${natsEntry.parts} parts`,
            natsEntry.age && `age ${formatUptime(natsEntry.age)}`,
            version(health.nats?.version ?? natsEntry.version, details),
            natsEntry.fips_mode && `FIPS ${natsEntry.fips_mode}`,
          ].filter(Boolean),
          to: natsPage ?? "#nats",
        },
      // Ready of admitted: a host that stopped reporting is not in total,
      // and stays in admitted, with no line of its own. The API leaves out an
      // admitted of 0.
      health?.agents &&
        canCall("GetAgents") && {
          key: "agents",
          tone:
            agentTone === "ok" &&
            health.agents.ready < (health.agents.admitted ?? 0)
              ? "warn"
              : agentTone,
          name: "Agents",
          values: [
            `${health.agents.ready}/${health.agents.admitted ?? 0} Ready`,
          ],
          to: "/agents",
        },
      reconcilers && {
        key: "reconcilers",
        tone: toneOf((a) => a.kind === "check" && a.name === "reconcilers"),
        name: "Reconcilers",
        values: [`${reconcilers.healthy}/${reconcilers.total} healthy`],
        to: "/reconcilers",
      },
      canCall("ListPKICerts") &&
        certs.length > 0 && {
          key: "certificates",
          tone: toneOf((a) => a.kind === "cert"),
          name: "Certificates",
          values: [
            soonest === undefined
              ? "none read"
              : soonest.expiry === Expiry.expired
                ? "one expired"
                : `first expires in ${soonest.days_left} days`,
          ],
          to: "/certificates",
        },
      processes.length > 0 &&
        canCall("ListPKITLS") && {
          key: "fips",
          // A process that is not approved needs a look, not a fix.
          tone: fipsApproved < processes.length ? "warn" : "ok",
          name: "FIPS",
          values: [
            `${fipsApproved}/${processes.length} processes approved in FIPS mode`,
          ],
          to: "/crypto",
        },
    ].filter((r) => !!r) as HealthRow[]
  ).sort((a, b) => rank[a.tone] - rank[b.tone]);

  return (
    <ContentArea>
      <PageHeader
        title="Dashboard"
        actions={
          health && (
            <Button
              variant="ghost"
              size="sm"
              className="border border-border"
              aria-expanded={details}
              onClick={() => setDetails(!details)}
            >
              {details ? "Hide details" : "Show details"}
            </Button>
          )
        }
        subtitle={
          health && (
            <HealthDot
              status={dotOf(attention[0]?.tone)}
              label={
                attention.length
                  ? `${plural(attention.length, "thing needs", "things need")} attention`
                  : "Nothing needs attention"
              }
            />
          )
        }
      />

      {loading && <Spinner />}

      {/* A failed poll keeps what the page last had, under the error. */}
      {error && (
        <ErrorBanner
          message={error}
          className="mb-4"
          onRetry={() => {
            void refreshHealth();
            void refreshAgents();
          }}
        />
      )}

      {!loading && health && (
        <>
          {needs.some((t) => t.n > 0) && (
            <section className="mb-6">
              <SectionLabel>Needs you</SectionLabel>
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                {needs.map((t) => (
                  <StatCard
                    key={t.label}
                    label={t.label}
                    to={t.to}
                    value={t.n}
                    detail={t.detail}
                    tone={t.n > 0 ? t.tone : undefined}
                  />
                ))}
              </div>
            </section>
          )}

          {healthRows.length > 0 && (
            <section className="mb-6">
              <SectionLabel>Health</SectionLabel>
              <Card className="divide-y divide-border/30 p-0">
                {healthRows.map((row) => (
                  <HealthLine key={row.key} row={row} />
                ))}
              </Card>
            </section>
          )}

          {attention.length > 0 && (
            <section className="mb-6">
              <SectionLabel>Needs attention</SectionLabel>
              <Card className="p-0">
                {attention.map((a, i) => (
                  <Link
                    key={i}
                    to={pageOf(a, controllerPage || undefined)}
                    className="flex items-center gap-2.5 border-b border-border/30 px-3 py-2.5 text-body text-text last:border-0 hover:bg-white/[0.04] focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-accent-light"
                  >
                    <HealthDot status={dotOf(a.tone)} />
                    <span className="min-w-0">{a.text}</span>
                    <span className="ml-auto flex shrink-0 items-center gap-1 whitespace-nowrap text-small text-heading-1">
                      Open
                      <ArrowRight aria-hidden className="h-3.5 w-3.5" />
                    </span>
                  </Link>
                ))}
              </Card>
            </section>
          )}

          {/* The controller and NATS side by side, the same width; the
              storage under them. */}
          <div className="mb-6 grid gap-4 lg:grid-cols-2">
            {grouped.controller.length > 0 && (
              <div id="controller" className="min-w-0 scroll-mt-20">
                <SectionLabel>
                  {controllerPage ? (
                    <TextLink to={controllerPage}>Controller</TextLink>
                  ) : (
                    "Controller"
                  )}
                </SectionLabel>
                <Card>
                  <CardContent className="p-0">
                    <RegistryHeader
                      entry={controllerEntry}
                      reference={details ? undefined : health.version}
                      full={details}
                      tls={tls.find("controller", controllerEntry?.hostname)}
                    />
                    {controllerEntry?.nats && (
                      <p className="border-b border-border/20 px-3 py-1.5 text-small text-text-muted wrap-anywhere">
                        NATS <NATSServer connection={controllerEntry.nats} />
                      </p>
                    )}
                    {grouped.controller.map((row, i) => (
                      <ComponentRow
                        key={row.name}
                        name={row.name}
                        status={row.status}
                        address={row.address}
                        url={row.url}
                        error={row.error}
                        to={row.to}
                        isLast={i === grouped.controller.length - 1}
                      />
                    ))}
                  </CardContent>
                </Card>
              </div>
            )}
            <div className="min-w-0 space-y-4">
              {grouped.nats.length > 0 && (
                <div id="nats" className="scroll-mt-20">
                  <SectionLabel>
                    {natsPage ? (
                      <TextLink to={natsPage}>NATS Server</TextLink>
                    ) : (
                      "NATS Server"
                    )}
                  </SectionLabel>
                  <Card>
                    <CardContent className="p-0">
                      <RegistryHeader
                        entry={natsEntry}
                        reference={details ? undefined : health.version}
                        full={details}
                        tls={tls.find("nats", natsEntry?.hostname)}
                      />
                      {health.nats && (
                        <p className="flex flex-wrap items-center gap-x-1 border-b border-border/20 px-3 py-1.5 text-small text-text-muted">
                          NATS {health.nats.version},{" "}
                          <TextLink href={health.nats.url} />
                        </p>
                      )}
                      {grouped.nats.map((row, i) => (
                        <ComponentRow
                          key={row.name}
                          name={row.name}
                          status={row.status}
                          address={row.address}
                          url={row.url}
                          error={row.error}
                          isLast={i === grouped.nats.length - 1}
                        />
                      ))}
                    </CardContent>
                  </Card>
                </div>
              )}

              {/* Storage, as osapi client health status prints it: a line
                  for each stream, bucket and object store. */}
              {details &&
                Boolean(
                  health.streams?.length ||
                  health.kv_buckets?.length ||
                  health.object_stores?.length,
                ) && (
                  <div>
                    <SectionLabel>Storage</SectionLabel>
                    <Card>
                      <CardContent>
                        <KVList
                          pairs={[
                            ...(health.streams ?? []).map(
                              (st): [string, ReactNode] => [
                                "Stream",
                                <>
                                  {st.name}{" "}
                                  <span className="text-text-muted">
                                    ({st.messages} msgs, {formatBytes(st.bytes)}
                                    , {st.consumers} consumers)
                                  </span>
                                </>,
                              ],
                            ),
                            ...(health.kv_buckets ?? []).map(
                              (kv): [string, ReactNode] => [
                                "Bucket",
                                <>
                                  {kv.name}{" "}
                                  <span className="text-text-muted">
                                    ({kv.keys} keys, {formatBytes(kv.bytes)})
                                  </span>
                                </>,
                              ],
                            ),
                            ...(health.object_stores ?? []).map(
                              (os): [string, ReactNode] => [
                                "Object store",
                                <>
                                  {os.name}{" "}
                                  <span className="text-text-muted">
                                    ({formatBytes(os.size)})
                                  </span>
                                </>,
                              ],
                            ),
                          ]}
                        />
                      </CardContent>
                    </Card>
                  </div>
                )}
            </div>
          </div>

          {/* Agents. Admission has the hosts that ask to join. */}
          {canCall("GetAgents") && (
            <section id="agents" className="scroll-mt-20">
              <SectionLabel>Agents ({fleet.length})</SectionLabel>
              {fleet.length === 0 && (
                <p className="text-body text-text-muted">None.</p>
              )}
              <AgentGrid
                agents={fleet}
                registry={health.registry}
                controllerVersion={health.version}
                tls={(h) => tls.find("agent", h)}
                onRefresh={refreshAgents}
              />
            </section>
          )}
        </>
      )}
    </ContentArea>
  );
}
