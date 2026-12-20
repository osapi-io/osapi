import { ComponentType } from "@/sdk/gen/schemas";
import { useMemo, type ReactNode } from "react";
import { AgentState } from "@/sdk/gen/schemas";
import { useVimScroll } from "@/hooks/use-vim-scroll";
import { ContentArea } from "@/components/layout/content-area";
import { AgentCard } from "@/components/domain/agent-card";
import { HealthDot } from "@/components/ui/health-dot";
import { ComponentRow } from "@/components/domain/component-row";
import { Card, CardContent } from "@/components/ui/card";
import { PageHeader } from "@/components/ui/page-header";
import { ErrorBanner } from "@/components/ui/error-banner";
import { StatCard } from "@/components/ui/stat-card";
import { FailedJobsCard } from "@/components/domain/failed-jobs-card";
import { useAuth } from "@/hooks/use-auth";
import { SectionLabel } from "@/components/ui/section-label";
import { Text } from "@/components/ui/text";
import { useHealth } from "@/hooks/use-health";
import { useAgents } from "@/hooks/use-agents";
import { useCerts } from "@/hooks/use-certs";
import { useTLS } from "@/hooks/use-tls";
import { usePending } from "@/hooks/use-pending";
import { CERT_WARN_DAYS, certSummary } from "@/lib/certs";
import { Activity } from "lucide-react";
import { Spinner } from "@/components/ui/spinner";
import { Count } from "@/components/ui/count";
import { KVList } from "@/components/ui/kv-list";
import { formatBytes } from "@/lib/format";
import { RegistryHeader } from "@/components/domain/registry-header";
import { NATSServer } from "@/components/domain/nats-server";
import { type SubRow, subRows } from "@/lib/registry";

export function Dashboard() {
  useVimScroll();
  const { canCall } = useAuth();
  const {
    data: health,
    error: healthErr,
    loading: healthLoading,
  } = useHealth();
  const {
    agents,
    error: agentErr,
    loading: agentLoading,
    refresh: refreshAgents,
  } = useAgents();
  const certs = useCerts();
  const tls = useTLS();
  const pending = usePending();
  const expiry = certSummary(certs.certs);
  const seesReconcilers = canCall("GetReconcilers");

  // Remove the pending agents. Admin > Admission manages them.
  const activeAgents = useMemo(
    () => agents.filter((a) => a.state !== AgentState.Pending),
    [agents],
  );

  const loading = healthLoading || agentLoading;
  const error = healthErr || agentErr;

  const controllerEntry = health?.registry?.find(
    (r) => r.type === ComponentType.controller,
  );
  const natsEntry = health?.registry?.find(
    (r) => r.type === ComponentType.nats,
  );
  const grouped = useMemo(
    () =>
      health
        ? {
            controller: [
              ...subRows(controllerEntry),
              // The reconcilers are not a connection: their row links to
              // their page.
              ...(health.checks ?? []).map((c): SubRow => {
                const loops = c.name === "reconcilers";
                return {
                  name: loops ? c.name : `${c.name} (connectivity)`,
                  status: c.status,
                  error: c.error,
                  to:
                    loops && seesReconcilers ? "/admin/reconcilers" : undefined,
                };
              }),
            ],
            nats: subRows(natsEntry),
          }
        : null,
    [health, controllerEntry, natsEntry, seesReconcilers],
  );

  return (
    <ContentArea>
      <PageHeader
        title="Dashboard"
        subtitle={
          // The overall health, in words, where the reader looks first.
          health ? (
            <span className="flex items-center gap-1.5">
              <HealthDot status={health.status === "ok" ? "ok" : "warn"} />
              {health.status === "ok"
                ? "All components healthy"
                : "Some components are not healthy"}
            </span>
          ) : (
            "Fleet health overview"
          )
        }
      />

      {loading && <Spinner />}

      {error && <ErrorBanner message={error} />}

      {!loading && !error && health && (
        <>
          {/* Row 1: what needs attention. The NATS version is in the NATS
              card and the consumer count is on the stream's line. */}
          <div className="mb-4 grid grid-cols-2 gap-3 lg:grid-cols-5">
            {health.agents && (
              <StatCard
                label="Agents"
                value={`${health.agents.ready}/${health.agents.total}`}
                detail={
                  health.agents.ready === health.agents.total ? (
                    "ready"
                  ) : (
                    <span className="text-status-pending">
                      {health.agents.total - health.agents.ready} not ready
                    </span>
                  )
                }
              />
            )}
            {health.jobs && (
              <FailedJobsCard jobs={health.jobs} canList={canCall("GetJobs")} />
            )}
            {health.jobs && (
              <StatCard
                label="Dead letters"
                to={
                  canCall("ListDeadLetters")
                    ? "/admin/jobs?view=deadletters"
                    : undefined
                }
                value={<Count n={health.jobs.dlq} kind="dlq" bare />}
                detail="jobs that used up their retries"
              />
            )}
            {canCall("ListPKICerts") && certs.certs.length > 0 && (
              <StatCard
                label="Certificates"
                value={
                  expiry.soonest ? (
                    <span
                      className={
                        (expiry.soonest?.days_left ?? 0) < CERT_WARN_DAYS
                          ? "text-status-error"
                          : undefined
                      }
                    >
                      {expiry.soonest?.days_left} days
                    </span>
                  ) : (
                    "none read"
                  )
                }
                detail={
                  expiry.soonest
                    ? `${expiry.soonest?.name} on ${expiry.soonest?.hostname} expires first; ${expiry.ok} of ${expiry.total} read`
                    : `${expiry.total} not made`
                }
                truncateDetail
              />
            )}
            <StatCard
              label="Controller"
              value={`up ${health.uptime}`}
              detail={health.version}
              truncateDetail
            />
          </div>

          {/* Row 2: the controller on the left; NATS and its storage on
              the right, so the short NATS card leaves no gap. */}
          <div className="mb-6 grid grid-cols-12 gap-4">
            {grouped && grouped.controller.length > 0 && (
              <div className="col-span-12 lg:col-span-7">
                <SectionLabel>Controller</SectionLabel>
                <Card>
                  <CardContent className="p-0">
                    <RegistryHeader
                      entry={controllerEntry}
                      reference={health.version}
                      tls={tls.find("controller", controllerEntry?.hostname)}
                    />
                    {controllerEntry?.nats && (
                      <p className="truncate border-b border-border/20 px-3 py-1.5 text-xs text-text-muted">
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
            <div className="col-span-12 space-y-4 lg:col-span-5">
              {grouped && grouped.nats.length > 0 && (
                <div>
                  <SectionLabel>NATS Server</SectionLabel>
                  <Card>
                    <CardContent className="p-0">
                      <RegistryHeader
                        entry={natsEntry}
                        reference={health.version}
                        tls={tls.find("nats", natsEntry?.hostname)}
                      />
                      {health.nats && (
                        <p className="truncate border-b border-border/20 px-3 py-1.5 text-xs text-text-muted">
                          NATS {health.nats.version}, {health.nats.url}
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
              {Boolean(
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
                                  ({st.messages} msgs, {formatBytes(st.bytes)},{" "}
                                  {st.consumers} consumers)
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

          {/* Agents. Admin > Admission manages the pending agents. */}
          <section>
            <SectionLabel icon={Activity}>
              Agents ({activeAgents.length})
            </SectionLabel>
            {activeAgents.length === 0 && (
              <Text variant="muted" as="p">
                None.
              </Text>
            )}
            <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
              {activeAgents.map((agent) => (
                <AgentCard
                  key={agent.hostname}
                  agent={agent}
                  controllerVersion={health.version}
                  tls={tls.find("agent", agent.hostname)}
                  changes={pending.find(agent.hostname)}
                  components={
                    health?.registry?.find(
                      (r) =>
                        r.type === "agent" && r.hostname === agent.hostname,
                    )?.components
                  }
                  onRefresh={refreshAgents}
                />
              ))}
            </div>
          </section>
        </>
      )}
    </ContentArea>
  );
}
