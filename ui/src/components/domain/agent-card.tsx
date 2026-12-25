import { useState, type ReactNode } from "react";
import { useDrain } from "@/hooks/use-drain";
import { AgentState, type TimelineEvent } from "@/sdk/gen/schemas";
import { Card, CardHeader, CardTitle, CardContent } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Chip } from "@/components/ui/chip";
import { HealthDot } from "@/components/ui/health-dot";
import { Text } from "@/components/ui/text";
import { TextLink } from "@/components/ui/text-link";
import { ConditionAlert } from "@/components/ui/condition-alert";
import { ConfirmModal } from "@/components/ui/confirm-modal";
import { FIPSLine } from "@/components/domain/registry-header";
import { TLSSummary } from "@/components/domain/tls-section";
import { PendingBadge } from "@/components/domain/pending-changes";
import { CopyField } from "@/components/ui/copy-field";
import { MetricValue } from "@/components/ui/metric-value";
import { KVList } from "@/components/ui/kv-list";
import { MemoryBar } from "@/components/domain/memory-bar";
import { NATSServer } from "@/components/domain/nats-server";
import { AgentTimeline } from "@/components/domain/agent-timeline";
import { useAuth } from "@/hooks/use-auth";
import { usePending } from "@/hooks/use-pending";
import { formatAgeSince, shortVersion } from "@/lib/format";
import { Monitor, Clock, Cpu, Pause, Play, Loader2 } from "lucide-react";
import type {
  AgentInfo,
  ComponentEntry,
  PendingEntry,
  PKITLSSection,
} from "@/sdk/gen/schemas";
import { useStatus } from "@/hooks/use-status";
import { getAgentDetails } from "@/sdk/gen/agent-management-api-agent-operations/agent-management-api-agent-operations";
import { unwrap } from "@/hooks/use-polling";

interface AgentCardProps {
  agent: AgentInfo;
  // components are the agent's sub-components, from its entry in the
  // health registry.
  components?: ComponentEntry[];
  // controllerVersion is the controller's build. The card shows the agent's
  // version only when it differs, since a mismatch is what a reader needs.
  controllerVersion?: string;
  // tls is the agent's TLS section, which its summary opens.
  tls?: PKITLSSection;
  // changes are the host's changes that wait for the controller's confirm.
  changes?: PendingEntry[];
  onRefresh?: () => void;
}

function NotReported() {
  return <span className="text-text-muted">-</span>;
}

/**
 * Timeline is the timeline of the agent behind a disclosure. Only agent get
 * carries it, so it reads it when a person opens it.
 */
function Timeline({ hostname }: { hostname: string }) {
  const [events, setEvents] = useState<TimelineEvent[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const onToggle = (e: React.SyntheticEvent<HTMLDetailsElement>) => {
    if (!e.currentTarget.open) return;
    setError(null);
    getAgentDetails(hostname)
      .then(
        (res) =>
          unwrap<AgentInfo>(res, "Failed to fetch the timeline").timeline ?? [],
      )
      .then(setEvents)
      .catch((err: Error) => setError(err.message));
  };
  return (
    <details className="mt-2 min-w-0 text-small" onToggle={onToggle}>
      <summary className="cursor-pointer text-text-muted hover:text-text">
        Timeline
      </summary>
      <div className="mt-1.5">
        {error && <p className="text-status-error">{error}</p>}
        {!error && events === null && (
          <p className="text-text-muted">Loading</p>
        )}
        {events && <AgentTimeline events={events} />}
      </div>
    </details>
  );
}

export function AgentCard({
  agent,
  components,
  controllerVersion,
  tls,
  changes,
  onRefresh,
}: AgentCardProps) {
  const { canCall } = useAuth();
  const statusColor = useStatus();
  const isPending = agent.state === AgentState.Pending;
  const isDrained =
    agent.state === AgentState.Draining || agent.state === AgentState.Cordoned;
  const canWrite = canCall("DrainAgent");
  const badgeVariant = statusColor.variant(agent.state);
  // The API lists only the conditions that hold.
  const activeConditions = agent.conditions ?? [];

  const { pending, acting, note, act } = useDrain(agent, onRefresh);
  // A drain asks first, as on the page of the agent. An undrain undoes a
  // drain, so it does not ask.
  const [asking, setAsking] = useState(false);

  // What the badge shows: the request while the agent has not acted on it,
  // else the state the agent reports.
  const shownState =
    pending === "drain"
      ? AgentState.Draining
      : pending === "undrain"
        ? "Undraining"
        : agent.state;

  return (
    <Card
      variant={activeConditions.length > 0 ? "warn" : "active"}
      className="flex flex-col"
    >
      <CardHeader>
        <Monitor className="h-4 w-4 shrink-0 text-text-muted" />
        <CardTitle className="min-w-0 truncate" title={agent.hostname}>
          <TextLink to={`/agents/${encodeURIComponent(agent.hostname)}`}>
            <span className="truncate whitespace-nowrap">{agent.hostname}</span>
          </TextLink>
        </CardTitle>
        <div className="ml-auto flex shrink-0 items-center gap-1.5">
          <PendingBadge hostname={agent.hostname} changes={changes ?? []} />
          {shownState && shownState !== AgentState.Ready ? (
            <Badge
              variant={pending ? "pending" : statusColor.variant(shownState)}
            >
              {shownState}
            </Badge>
          ) : (
            <Badge variant={badgeVariant}>{agent.state}</Badge>
          )}
        </div>
      </CardHeader>
      <CardContent className="flex flex-1 flex-col">
        {isPending && (
          <Text variant="muted" as="p" className="mt-1 italic">
            Awaiting admission
          </Text>
        )}

        {activeConditions.length > 0 && (
          <div className="mt-2 space-y-1">
            {activeConditions.map((c) => (
              <ConditionAlert key={c.type} type={c.type} />
            ))}
          </div>
        )}

        {agent.labels && Object.keys(agent.labels).length > 0 && (
          <div className="mt-2 flex flex-wrap gap-1">
            {Object.entries(agent.labels).map(([k, v]) => (
              <Chip key={k}>
                {k}:{v}
              </Chip>
            ))}
          </div>
        )}

        {/* A value that the agent does not report is a dash. */}
        <div className="mt-2 grid grid-cols-2 gap-2">
          <MetricValue icon={Clock}>
            {agent.started_at ? (
              <span title={agent.uptime && `Uptime ${agent.uptime}`}>
                age {formatAgeSince(agent.started_at)}
              </span>
            ) : (
              <NotReported />
            )}
          </MetricValue>
          <MetricValue icon={Cpu}>
            {agent.load_average ? (
              agent.load_average["1min"].toFixed(2)
            ) : (
              <NotReported />
            )}
          </MetricValue>
        </div>

        <KVList
          className="mt-1.5"
          pairs={[
            [
              "Memory",
              agent.memory && <MemoryBar key="m" memory={agent.memory} />,
            ],
            [
              "OS",
              agent.os_info && (
                <>
                  {agent.os_info.distribution}{" "}
                  <span className="text-text-muted">
                    {agent.os_info.version}
                  </span>
                </>
              ),
            ],
            // The NATS server that the agent is on, from its heartbeat.
            [
              "NATS",
              agent.nats && <NATSServer key="n" connection={agent.nats} />,
            ],
            // The config that the controller holds for the agent, and
            // whether the agent applied it yet.
            ...(agent.config_wanted
              ? [
                  [
                    "Config",
                    <span
                      key="c"
                      className={
                        agent.config_behind ? "text-status-pending" : undefined
                      }
                    >
                      v{agent.config_version ?? 0}
                      {agent.config_behind &&
                        `, applying v${agent.config_wanted}`}
                    </span>,
                  ] as [string, ReactNode],
                ]
              : []),
            // The FIPS mode, with each gap in its tooltip, then the
            // certificate, which opens the TLS section.
            ...(agent.fips
              ? [
                  ["FIPS", <FIPSLine key="f" process={agent} />] as [
                    string,
                    ReactNode,
                  ],
                ]
              : []),
            ...(tls
              ? [
                  ["TLS", <TLSSummary key="t" section={tls} />] as [
                    string,
                    ReactNode,
                  ],
                ]
              : []),
            // The version only when it is not the controller's: a
            // mismatch is the case that matters. Short, the full one on
            // hover.
            ...(agent.version &&
            controllerVersion &&
            agent.version !== controllerVersion
              ? [
                  [
                    "Version",
                    <span
                      key="v"
                      className="text-status-pending"
                      title={agent.version}
                    >
                      {shortVersion(agent.version)}
                    </span>,
                  ] as [string, ReactNode],
                ]
              : []),
          ]}
        />

        {components && components.length > 0 && (
          <div className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1">
            {components.map((comp) => (
              <div
                key={comp.type}
                className="flex items-center gap-1 text-small"
              >
                <HealthDot status={statusColor.dot(comp.status)} />
                <span className="text-text-muted">{comp.type}</span>
              </div>
            ))}
          </div>
        )}

        {/* The identity, which nobody scans, behind a disclosure. */}
        {(agent.machine_id || agent.fingerprint) && (
          <details className="mt-2 text-small">
            <summary className="cursor-pointer text-text-muted hover:text-text">
              Identity
            </summary>
            <div className="mt-1 space-y-0.5">
              {agent.machine_id && (
                <CopyField label="Machine ID" value={agent.machine_id} />
              )}
              {agent.fingerprint && (
                <CopyField label="Fingerprint" value={agent.fingerprint} />
              )}
            </div>
          </details>
        )}

        {!isPending && <Timeline hostname={agent.hostname} />}

        <div className="mt-auto pt-2">
          {/* Drain / Undrain: hidden when pending */}
          {canWrite && !isPending && (
            <div className="mt-2 border-t border-border/30 pt-2">
              {(pending ? pending === "drain" : isDrained) ? (
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => act("undrain")}
                  disabled={acting || pending !== null}
                >
                  {acting || pending ? (
                    <Loader2 className="h-3 w-3 animate-spin" />
                  ) : (
                    <Play className="h-3 w-3" />
                  )}
                  {pending === "drain" ? "Draining" : "Undrain"}
                </Button>
              ) : (
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => setAsking(true)}
                  disabled={acting || pending !== null}
                >
                  {acting || pending ? (
                    <Loader2 className="h-3 w-3 animate-spin" />
                  ) : (
                    <Pause className="h-3 w-3" />
                  )}
                  {pending === "undrain" ? "Undraining" : "Drain"}
                </Button>
              )}
              <ConfirmModal
                open={asking}
                title={`Drain ${agent.hostname}?`}
                action="Drain"
                danger={false}
                busy={acting}
                onConfirm={() => void act("drain").then(() => setAsking(false))}
                onClose={() => setAsking(false)}
              >
                {agent.hostname} stops taking new jobs, and its running jobs
                finish. Undrain takes it back.
              </ConfirmModal>
              {note && (
                <Text
                  variant={note.error ? "warn" : "muted"}
                  as="p"
                  className="mt-1 text-small"
                >
                  {note.text}
                </Text>
              )}
            </div>
          )}
        </div>
      </CardContent>
    </Card>
  );
}

/**
 * AgentGrid is the agents as cards: 3 wide from 1280px, 2 from 1024px, 1
 * on a phone.
 */
export function AgentGrid({
  agents,
  registry,
  controllerVersion,
  tls,
  onRefresh,
}: {
  agents: AgentInfo[];
  /** The health registry, for the parts of each agent. */
  registry?: ComponentEntry[];
  controllerVersion?: string;
  /** The TLS section of an agent, by hostname. */
  tls?: (hostname: string) => PKITLSSection | undefined;
  onRefresh?: () => void;
}) {
  const pending = usePending();
  return (
    <div className="grid grid-cols-1 gap-3 lg:grid-cols-2 xl:grid-cols-3">
      {agents.map((a) => (
        <AgentCard
          key={a.hostname}
          agent={a}
          components={
            registry?.find(
              (r) => r.type === "agent" && r.hostname === a.hostname,
            )?.components
          }
          controllerVersion={controllerVersion}
          tls={tls?.(a.hostname)}
          changes={pending.find(a.hostname)}
          onRefresh={onRefresh}
        />
      ))}
    </div>
  );
}
