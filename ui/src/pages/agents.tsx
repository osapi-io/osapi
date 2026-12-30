import { useState } from "react";
import { useSearchParams } from "react-router-dom";
import { ListPage } from "@/components/layout/list-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { AgentGrid } from "@/components/domain/agent-card";
import { FIPSBadge } from "@/components/domain/fips-badge";
import { MemoryBar } from "@/components/domain/memory-bar";
import { PendingBadge } from "@/components/domain/pending-changes";
import { Chip } from "@/components/ui/chip";
import { useAgents } from "@/hooks/use-agents";
import { useAuth } from "@/hooks/use-auth";
import { useHealth } from "@/hooks/use-health";
import { useTLS } from "@/hooks/use-tls";
import { formatAgeSince, shortVersion } from "@/lib/format";
import { patchParams } from "@/lib/search-params";
import { AgentState, ConditionType, type AgentInfo } from "@/sdk/gen/schemas";

const VIEW_KEY = "osapi.agents.view";
const dash = <span className="text-text-muted">-</span>;

// limitTypes are the conditions of the limits of a host, which the Limits
// chip lists: a directive that systemd does not apply, and a cap that a
// component nears.
const limitTypes: string[] = [
  ConditionType.LimitsDiffer,
  ConditionType.LimitsNear,
];
const hasLimitCondition = (a: AgentInfo) =>
  (a.conditions ?? []).some((c) => limitTypes.includes(c.type));

/**
 * Agents is the agents of the fleet, as osapi client agent list prints
 * them: a table, which scales to many hosts, or cards, kept in local
 * storage. A chip for each state, with its count, sets ?status=, and a
 * label sets ?label=. The Limits chip sets ?limits=1: the hosts with a
 * condition of the limits, from the conditions of the API. Admission has
 * the hosts that ask to join.
 */
export function Agents() {
  const { canCall } = useAuth();
  const { agents, error, loading, refresh } = useAgents();
  const health = useHealth();
  const tls = useTLS();
  const [params, setParams] = useSearchParams();
  const [view, setView] = useState(
    () => localStorage.getItem(VIEW_KEY) ?? "table",
  );

  if (!canCall("GetAgents")) {
    return <PermissionDenied title="Agents" what="the agents" />;
  }

  const state = params.get("status");
  const label = params.get("label");
  const limits = params.get("limits") === "1";
  const toggleLabel = (l: string) =>
    setParams((p) => patchParams(p, { label: p.get("label") === l ? "" : l }));
  const pick = (v: string) => {
    localStorage.setItem(VIEW_KEY, v);
    setView(v);
  };

  const fleet = agents.filter((a) => a.state !== AgentState.Pending);
  const states = [...new Set(fleet.map((a) => a.state))];
  const limited = fleet.filter(hasLimitCondition);
  const rows = fleet.filter(
    (a) =>
      (!state || a.state === state) &&
      (!limits || hasLimitCondition(a)) &&
      (!label ||
        Object.entries(a.labels ?? {}).some(([k, v]) => `${k}:${v}` === label)),
  );

  return (
    <ListPage<AgentInfo>
      title="Agents"
      description="The hosts of the fleet. Admission has the hosts that ask to join."
      actions={
        <>
          <Chip
            active={limits}
            onClick={() =>
              setParams((p) => patchParams(p, { limits: limits ? "" : "1" }))
            }
          >
            Limits ({limited.length})
          </Chip>
          {label && (
            <Chip active onClick={() => toggleLabel(label)}>
              {label} ✕
            </Chip>
          )}
          <div role="group" aria-label="View" className="flex gap-1">
            {["table", "cards"].map((v) => (
              <Chip key={v} active={view === v} onClick={() => pick(v)}>
                {v === "table" ? "Table" : "Cards"}
              </Chip>
            ))}
          </div>
        </>
      }
      filter={{
        options: states.map((s) => ({
          value: s,
          label: s,
          count: fleet.filter((a) => a.state === s).length,
        })),
        total: fleet.length,
      }}
      loading={loading}
      error={error}
      onRetry={refresh}
      body={
        view === "cards" ? (
          <AgentGrid
            agents={rows}
            registry={health.data?.registry}
            controllerVersion={health.data?.version}
            tls={(h) => tls.find("agent", h)}
            onRefresh={refresh}
          />
        ) : undefined
      }
      rows={rows}
      getRowKey={(a) => a.hostname}
      status={(a) => a.state}
      statusTitle={(a) =>
        (a.conditions ?? []).map((c) => c.type).join(", ") || undefined
      }
      nameHeader="Host"
      name={(a) => a.hostname}
      to={(a) => `/agents/${encodeURIComponent(a.hostname)}`}
      columns={[
        {
          header: "Labels",
          cell: (a) =>
            Object.keys(a.labels ?? {}).length === 0 ? (
              dash
            ) : (
              // A label filters; it does not open the agent.
              <span
                className="flex flex-wrap gap-1"
                onClick={(e) => e.stopPropagation()}
              >
                {Object.entries(a.labels ?? {}).map(([k, v]) => (
                  <Chip
                    key={k}
                    active={label === `${k}:${v}`}
                    onClick={() => toggleLabel(`${k}:${v}`)}
                  >
                    {k}:{v}
                  </Chip>
                ))}
              </span>
            ),
        },
        {
          header: "OS",
          cell: (a) =>
            a.os_info ? (
              <span className="whitespace-nowrap">
                {a.os_info.distribution} {a.os_info.version}
              </span>
            ) : (
              dash
            ),
        },
        {
          header: "Version",
          cell: (a) =>
            a.version ? (
              <span className="whitespace-nowrap" title={a.version}>
                {shortVersion(a.version)}
                {a.build && (
                  <span className="text-text-muted"> · {a.build}</span>
                )}
              </span>
            ) : (
              dash
            ),
        },
        {
          header: "Extensions",
          // The API gives the count and the flag, such as 3 differs.
          cell: (a) =>
            a.extension_count ? (
              <span
                className={
                  a.extensions_differ ? "text-status-pending" : undefined
                }
              >
                {a.extension_count}
              </span>
            ) : (
              dash
            ),
        },
        {
          header: "Age",
          cell: (a) =>
            a.started_at ? (
              <span
                className="whitespace-nowrap"
                title={a.uptime && `Uptime ${a.uptime}`}
              >
                {formatAgeSince(a.started_at)}
              </span>
            ) : (
              dash
            ),
        },
        {
          header: "Load",
          cell: (a) => a.load_average?.["1min"].toFixed(2) ?? dash,
        },
        { header: "Memory", cell: (a) => <MemoryBar memory={a.memory} /> },
        {
          header: "FIPS",
          cell: (a) => <FIPSBadge process={a} />,
        },
        {
          header: "Pending",
          cell: (a) => (
            // The badge opens the pending changes, not the agent.
            <span onClick={(e) => e.stopPropagation()}>
              <PendingBadge hostname={a.hostname} count={a.pending_changes} />
            </span>
          ),
        },
      ]}
    />
  );
}
