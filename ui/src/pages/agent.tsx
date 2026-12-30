import type { ReactNode } from "react";
import { useParams } from "react-router-dom";
import { getAgentDetails } from "@/sdk/gen/agent-management-api-agent-operations/agent-management-api-agent-operations";
import {
  AgentState,
  Expiry,
  type AgentInfo,
  type NetworkInterfaceResponse,
  type NodeCondition,
  type RouteResponse,
} from "@/sdk/gen/schemas";
import { unwrap, usePolling } from "@/hooks/use-polling";
import { useAuth } from "@/hooks/use-auth";
import { useCatalog } from "@/hooks/use-catalog";
import { useCerts } from "@/hooks/use-certs";
import { useDrain } from "@/hooks/use-drain";
import { useTimeline } from "@/hooks/use-timeline";
import { DetailPage } from "@/components/layout/detail-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { ActionButtons, type Action } from "@/components/ui/action-buttons";
import { Chip } from "@/components/ui/chip";
import { Time } from "@/components/ui/time";
import { formatAgeSince } from "@/lib/format";
import { factRows, type FactRow } from "@/lib/facts";
import { Card, CardContent } from "@/components/ui/card";
import { CopyField } from "@/components/ui/copy-field";
import { DataTable } from "@/components/ui/data-table";
import { KVList } from "@/components/ui/kv-list";
import { SectionLabel } from "@/components/ui/section-label";
import { TextLink } from "@/components/ui/text-link";
import { Timeline } from "@/components/domain/timeline";
import { FIPSBadge } from "@/components/domain/fips-badge";
import { TLSListeners } from "@/components/domain/tls-section";
import { MemoryBar } from "@/components/domain/memory-bar";
import { NATSServer } from "@/components/domain/nats-server";
import { ExtensionTable } from "@/components/domain/extension-table";
import { LimitsSection } from "@/components/domain/limits-section";
import { RolloutOf } from "@/components/domain/rollout-of";

/**
 * AgentPage is the page of one agent, from GET /api/agent/{hostname}, as
 * osapi client agent get prints it, in tabs: its fields with its
 * extensions, its network and the fact of each gohai extension, each field
 * with its type when the catalog has it; its timeline, from
 * GET /api/timeline; its conditions; and the JSON of the answer. The
 * Overview has the limits of the host after the extensions.
 * Drain and Undrain are labeled buttons, for a role that may call them.
 */
export function AgentPage() {
  const { hostname = "" } = useParams();
  const { canCall } = useAuth();
  const allowed = canCall("GetAgentDetails");
  const detail = usePolling(
    async () =>
      unwrap<AgentInfo>(
        await getAgentDetails(hostname),
        "Failed to fetch the agent",
      ),
    [hostname],
    { enabled: allowed },
  );

  if (!allowed) {
    return <PermissionDenied title={hostname} what="the agent" />;
  }

  // A failed read keeps the agent that the page last had, under the error.
  return detail.data ? (
    <AgentView
      agent={detail.data}
      refresh={detail.refresh}
      error={detail.error}
    />
  ) : (
    <DetailPage
      parent={{ label: "Agents", to: "/agents" }}
      title={hostname}
      loading={detail.loading}
      error={detail.error}
      onRetry={detail.refresh}
      tabs={[]}
    />
  );
}

function AgentView({
  agent,
  refresh,
  error,
}: {
  agent: AgentInfo;
  refresh: () => void;
  error: string | null;
}) {
  const { canCall } = useAuth();
  const { pending, acting, note, act } = useDrain(agent, refresh);
  const timeline = useTimeline({ agent: agent.hostname });

  // What the badge shows: the request while the agent has not acted on it,
  // else the state the agent reports.
  const shownState =
    pending === "drain"
      ? AgentState.Draining
      : pending === "undrain"
        ? "Undraining"
        : agent.state;
  const drained =
    agent.state === AgentState.Draining || agent.state === AgentState.Cordoned;
  const undrain = pending ? pending === "drain" : drained;
  const operation = undrain ? "UndrainAgent" : "DrainAgent";

  // A drain asks first. An undrain undoes a drain, so it does not ask. While
  // the agent has not acted on a request, it has no action.
  const actions: Action[] =
    agent.state === AgentState.Pending ||
    !canCall(operation) ||
    acting ||
    pending
      ? []
      : [
          undrain
            ? {
                label: "Undrain",
                primary: true,
                onSelect: () => act("undrain"),
              }
            : {
                label: "Drain",
                onSelect: () => act("drain"),
                confirm: {
                  title: `Drain ${agent.hostname}?`,
                  message: `${agent.hostname} stops taking new jobs, and its running jobs finish. Undrain takes it back.`,
                  confirmLabel: "Drain",
                },
              },
        ];

  const conditions = agent.conditions ?? [];

  return (
    <DetailPage
      parent={{ label: "Agents", to: "/agents" }}
      title={agent.hostname}
      status={shownState}
      subtitle={note && !note.error ? note.text : undefined}
      actions={actions.length > 0 && <ActionButtons actions={actions} />}
      error={error}
      onRetry={refresh}
      actionError={note?.error ? note.text : null}
      raw={agent}
      tabs={[
        {
          id: "overview",
          label: "Overview",
          content: <Overview agent={agent} />,
        },
        {
          id: "timeline",
          label: "Timeline",
          content: (
            <Timeline
              items={timeline.items}
              error={timeline.error}
              caption="The events of the agent, and the changes of it in the audit log"
              empty="No events yet"
            />
          ),
        },
        {
          id: "conditions",
          label: "Conditions",
          count: conditions.length,
          content: (
            <DataTable<NodeCondition>
              rows={conditions}
              getRowKey={(c) => c.type}
              empty="No condition holds."
              columns={[
                { header: "Type", cell: (c) => c.type },
                { header: "Reason", cell: (c) => c.reason || "-" },
                {
                  header: "Last change",
                  cell: (c) => <Time value={c.last_transition_time} />,
                },
              ]}
            />
          ),
        },
      ]}
    />
  );
}

/** The certificate of the host that expires first, with a link to all. */
function SoonestCert({ hostname }: { hostname: string }) {
  const { soonest } = useCerts(hostname);
  if (!soonest) return null;
  const days = soonest.days_left;
  return (
    <span className="inline-flex flex-wrap items-center gap-x-2">
      <span
        className={
          soonest.expiry === Expiry.ok ? undefined : "text-status-error"
        }
      >
        {soonest.name} expires in {days} days
      </span>
      <TextLink to="/certificates">Certificates</TextLink>
    </span>
  );
}

/** The fields of the agent, in the order of osapi client agent get. */
function Overview({ agent }: { agent: AgentInfo }) {
  const { collector } = useCatalog();
  const pairs: [string, ReactNode][] = [
    [
      "Machine ID",
      agent.machine_id && <CopyField label="" value={agent.machine_id} />,
    ],
    [
      "Fingerprint",
      agent.fingerprint && <CopyField label="" value={agent.fingerprint} />,
    ],
    [
      "Version",
      agent.version && (
        <span>
          {agent.version}
          {agent.build && (
            <span className="text-text-muted"> · {agent.build}</span>
          )}
        </span>
      ),
    ],
    ["Gohai version", agent.gohai_version],
    [
      "Labels",
      agent.labels && Object.keys(agent.labels).length > 0 && (
        <span className="flex flex-wrap gap-1">
          {Object.entries(agent.labels).map(([k, v]) => (
            <Chip key={k}>
              {k}:{v}
              {/* The API gives the owner: the cluster file or a person. */}
              {agent.label_owners?.[k] && (
                <span className="text-text-muted">
                  {" "}
                  · {agent.label_owners[k]}
                </span>
              )}
            </Chip>
          ))}
        </span>
      ),
    ],
    // The agent reports these labels, and the controller does not count them.
    [
      "Reported labels",
      agent.reported_labels &&
        Object.keys(agent.reported_labels).length > 0 && (
          <span className="flex flex-wrap gap-1">
            {Object.entries(agent.reported_labels).map(([k, v]) => (
              <Chip key={k} className="border-dashed">
                {k}:{v}
              </Chip>
            ))}
          </span>
        ),
    ],
    ["Age", agent.started_at && formatAgeSince(agent.started_at)],
    ["Uptime", agent.uptime],
    ["Load", agent.load_average?.["1min"].toFixed(2)],
    ["Memory", agent.memory && <MemoryBar memory={agent.memory} />],
    [
      "OS",
      agent.os_info && `${agent.os_info.distribution} ${agent.os_info.version}`,
    ],
    ["OS family", agent.os_info?.family],
    ["Kernel", agent.kernel_version],
    ["Architecture", agent.architecture],
    ["CPUs", agent.cpu_count],
    ["FQDN", agent.fqdn],
    ["Service manager", agent.service_mgr],
    ["Package manager", agent.package_mgr],
    ["Primary interface", agent.primary_interface],
    ["NATS", agent.nats && <NATSServer connection={agent.nats} />],
    ["Last seen", agent.registered_at && <Time value={agent.registered_at} />],
    [
      "Config",
      agent.config_wanted !== undefined &&
        `v${agent.config_version ?? 0}${agent.config_behind ? `, applying v${agent.config_wanted}` : ""}`,
    ],
    [
      "Controller key",
      agent.controller_key && (
        <CopyField label="" value={agent.controller_key} />
      ),
    ],
    [
      "Controller key next",
      agent.controller_key_next && (
        <CopyField label="" value={agent.controller_key_next} />
      ),
    ],
    [
      "NATS certificate next",
      agent.nats_cert_next && (
        <CopyField label="" value={agent.nats_cert_next} />
      ),
    ],
    ["FIPS", <FIPSBadge process={agent} />],
    ["Certificate", <SoonestCert hostname={agent.hostname} />],
    ["Rollout", <RolloutOf machineID={agent.machine_id} />],
    [
      "Missing programs",
      agent.missing_programs?.length ? agent.missing_programs.join(", ") : null,
    ],
  ];
  return (
    <div className="space-y-6">
      <Card>
        <CardContent>
          <KVList pairs={pairs} />
        </CardContent>
      </Card>

      {agent.extensions?.length ? (
        <section>
          <SectionLabel>
            Extensions{" "}
            <span
              className={
                agent.extensions_differ ? "text-status-pending" : undefined
              }
            >
              {agent.extension_count}
            </span>
          </SectionLabel>
          <ExtensionTable rows={agent.extensions} />
        </section>
      ) : null}

      {agent.limits && <LimitsSection limits={agent.limits} />}

      {agent.crypto?.listeners?.length ? (
        <section>
          <SectionLabel>TLS listeners</SectionLabel>
          <TLSListeners rows={agent.crypto.listeners} />
        </section>
      ) : null}

      <section>
        <SectionLabel>Interfaces</SectionLabel>
        <DataTable<NetworkInterfaceResponse>
          rows={agent.interfaces ?? []}
          getRowKey={(i) => i.name}
          columns={[
            { header: "Name", cell: (i) => i.name },
            { header: "IPv4", cell: (i) => i.ipv4 || "-" },
            { header: "IPv6", cell: (i) => i.ipv6 || "-" },
            { header: "MAC", cell: (i) => i.mac || "-" },
          ]}
        />
      </section>

      <section>
        <SectionLabel>Routes</SectionLabel>
        <DataTable<RouteResponse>
          rows={agent.routes ?? []}
          getRowKey={(r, i) => `${r.destination}/${r.mask}/${r.interface}/${i}`}
          columns={[
            { header: "Destination", cell: (r) => r.destination },
            { header: "Mask", cell: (r) => r.mask || "-" },
            { header: "Gateway", cell: (r) => r.gateway },
            { header: "Interface", cell: (r) => r.interface },
            { header: "Metric", cell: (r) => r.metric ?? "-" },
          ]}
        />
      </section>

      {agent.facts && Object.keys(agent.facts).length > 0 && (
        <section>
          <SectionLabel>Facts</SectionLabel>
          <DataTable<FactRow>
            rows={Object.entries(agent.facts).flatMap(([name, v]) =>
              factRows(name, v, collector(name)?.fields),
            )}
            getRowKey={(r) => r.key}
            columns={[
              {
                header: "Key",
                cell: (r) => <span className="font-mono">{r.key}</span>,
              },
              {
                header: "Type",
                cell: (r) =>
                  r.type ? (
                    <span className="font-mono">{r.type}</span>
                  ) : (
                    <span className="text-text-muted">-</span>
                  ),
              },
              {
                header: "Value",
                cell: (r) => (
                  <span className="whitespace-pre-line">{r.value}</span>
                ),
              },
            ]}
          />
        </section>
      )}
    </div>
  );
}
