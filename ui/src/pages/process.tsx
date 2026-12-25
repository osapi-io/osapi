import { useParams } from "react-router-dom";
import {
  getPKIKeyRotation,
  getPKINATSCertRotation,
} from "@/sdk/gen/pki-api-pki-operations/pki-api-pki-operations";
import { useAuditTimeline } from "@/hooks/use-audit-timeline";
import { useAuth } from "@/hooks/use-auth";
import { useHealth } from "@/hooks/use-health";
import { unwrap, usePolling } from "@/hooks/use-polling";
import { useTLS } from "@/hooks/use-tls";
import { DetailPage } from "@/components/layout/detail-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { Timeline } from "@/components/domain/timeline";
import { ComponentRow } from "@/components/domain/component-row";
import { NATSServer } from "@/components/domain/nats-server";
import { TLSSummary } from "@/components/domain/tls-section";
import { Card, CardContent } from "@/components/ui/card";
import { CopyField } from "@/components/ui/copy-field";
import { DataTable } from "@/components/ui/data-table";
import { KVList } from "@/components/ui/kv-list";
import { SectionLabel } from "@/components/ui/section-label";
import { StatusBadge } from "@/components/ui/status-badge";
import { Text } from "@/components/ui/text";
import { TextLink } from "@/components/ui/text-link";
import { Time } from "@/components/ui/time";
import { formatBytes, formatUptime, shortVersion } from "@/lib/format";
import { controllerRows, subRows } from "@/lib/registry";
import { componentItem } from "@/lib/timeline";
import type {
  AuditEntry,
  ComponentTimeline,
  PKINATSCertRotation,
  PKINATSCertRotationAgent,
} from "@/sdk/gen/schemas";
import { ComponentType } from "@/sdk/gen/schemas";
import { getHealthTimeline } from "@/sdk/gen/health-check-api-health/health-check-api-health";

// What each process reads from the audit log: the paths of the writes of
// people, the actions of osapi, and the targets of those actions.
const kinds = {
  controller: {
    title: "Controller",
    parent: "Controller",
    audit: ["/api/pki/key", "cert.", "key.rotate"],
    target: (t: string) => t === "api" || t.startsWith("controller"),
    caption:
      "The certificates and the keys of the controller that osapi made or rotated, and the key rotations of people, from the audit log",
    rotation: {
      title: "Controller key",
      operation: "GetPKIKeyRotation",
      read: getPKIKeyRotation,
    },
  },
  nats: {
    title: "NATS server",
    parent: "NATS",
    audit: ["/api/pki/nats", "cert."],
    target: (t: string) => t.startsWith("nats"),
    caption:
      "The certificates of the NATS server that osapi made, switched or rotated, and the rotations of people, from the audit log",
    rotation: {
      title: "NATS certificate",
      operation: "GetPKINATSCertRotation",
      read: getPKINATSCertRotation,
    },
  },
} as const;

/**
 * ProcessPage is the controller at /controller/<host>, or a NATS server at
 * /nats/<host>: the card of the Dashboard in full as Overview, then
 * Timeline, and Raw, the entry of the registry. Timeline has two lists:
 * the events that the process wrote, from GET /api/health/timeline, and
 * its keys and certificates, from the audit log.
 *
 * shortcut: the first page of the events only, 100 events; read the pages
 * after it by next when a process has more.
 */
export function ProcessPage({ kind }: { kind: "controller" | "nats" }) {
  const { host = "" } = useParams();
  const { canCall } = useAuth();
  const { data: health, error, loading, refresh } = useHealth();
  const tls = useTLS();
  const k = kinds[kind];
  // A system entry is of this process by its target; a request of a user
  // is by its path.
  const history = useAuditTimeline(
    [...k.audit],
    true,
    (e: AuditEntry) => e.actor === "user" || k.target(e.target ?? ""),
  );
  const events = usePolling(
    async () =>
      unwrap<ComponentTimeline>(
        await getHealthTimeline({ component: ComponentType[kind], host }),
        "Failed to read the timeline",
      ),
    [kind, host],
    { enabled: canCall("GetHealthTimeline") },
  );

  if (!canCall("GetHealthStatus")) {
    return <PermissionDenied title={host} what="the health of osapi" />;
  }

  const entry = health?.registry?.find(
    (r) => r.type === ComponentType[kind] && r.hostname === host,
  );
  const rows =
    kind === "controller"
      ? controllerRows(health, entry, canCall("GetReconcilers"))
      : subRows(entry);
  const version =
    entry?.version ?? (kind === "controller" ? health?.version : undefined);
  const section = tls.find(kind, host);

  return (
    <DetailPage
      parent={{ label: "Dashboard", to: "/#control-plane" }}
      title={host}
      status={entry?.status}
      subtitle={
        entry && (
          <span className="flex flex-wrap gap-x-4">
            <span>{k.title}</span>
            {entry.age && <span>age {formatUptime(entry.age)}</span>}
            {version && <span title={version}>{shortVersion(version)}</span>}
          </span>
        )
      }
      loading={loading}
      error={
        error ??
        (health && !entry ? `No ${k.parent} on ${host} reports now` : null)
      }
      onRetry={refresh}
      raw={entry}
      tabs={
        entry
          ? [
              {
                id: "overview",
                label: "Overview",
                content: (
                  <div className="grid gap-4 lg:grid-cols-2">
                    <div className="space-y-2">
                      <KVList
                        pairs={[
                          [
                            "Status",
                            <span className="inline-flex flex-wrap items-center gap-2">
                              <StatusBadge status={entry.status ?? "unknown"} />
                              {entry.conditions?.length ? (
                                <Text variant="warn">
                                  {entry.conditions.join(", ")}
                                </Text>
                              ) : null}
                            </span>,
                          ],
                          ["Age", entry.age && formatUptime(entry.age)],
                          [
                            "Version",
                            version && (
                              <span title={version}>
                                {shortVersion(version)}
                              </span>
                            ),
                          ],
                          [
                            "FIPS",
                            entry.fips && (
                              <span title={entry.crypto?.gaps?.join("\n")}>
                                {entry.fips}
                              </span>
                            ),
                          ],
                          [
                            "CPU",
                            entry.cpu_percent != null &&
                              `${entry.cpu_percent.toFixed(1)}%`,
                          ],
                          [
                            "Memory",
                            entry.mem_bytes != null &&
                              formatBytes(entry.mem_bytes),
                          ],
                          [
                            "NATS",
                            kind === "controller"
                              ? entry.nats && (
                                  <NATSServer connection={entry.nats} />
                                )
                              : health?.nats && (
                                  <span className="inline-flex flex-wrap items-center gap-x-1">
                                    {health.nats.version},{" "}
                                    <TextLink href={health.nats.url} />
                                  </span>
                                ),
                          ],
                        ]}
                      />
                      {section && <TLSSummary section={section} />}
                      <Rotation kind={kind} />
                    </div>
                    <div>
                      <SectionLabel>Components ({rows.length})</SectionLabel>
                      <Card className="p-0">
                        <CardContent className="p-0">
                          {rows.map((row, i) => (
                            <ComponentRow
                              key={row.name}
                              name={row.name}
                              status={row.status}
                              address={row.address}
                              url={row.url}
                              error={row.error}
                              to={row.to}
                              isLast={i === rows.length - 1}
                            />
                          ))}
                        </CardContent>
                      </Card>
                    </div>
                  </div>
                ),
              },
              ...(canCall("GetHealthTimeline") || canCall("GetAuditLogs")
                ? [
                    {
                      id: "timeline",
                      label: "Timeline",
                      content: (
                        <div className="space-y-6">
                          {canCall("GetHealthTimeline") && (
                            <section>
                              <SectionLabel>Events</SectionLabel>
                              <Timeline
                                items={(events.data?.items ?? []).map(
                                  componentItem,
                                )}
                                error={events.error}
                                caption={`The events that the ${k.parent} process wrote: starts, stops, changes of health, leases and certificate rotations`}
                                empty="No events yet"
                              />
                            </section>
                          )}
                          {canCall("GetAuditLogs") && (
                            <section>
                              <SectionLabel>Changes</SectionLabel>
                              <Timeline
                                items={history.items}
                                error={history.error}
                                caption={k.caption}
                                empty="No changes yet"
                              />
                            </section>
                          )}
                        </div>
                      ),
                    },
                  ]
                : []),
            ]
          : []
      }
    />
  );
}

/**
 * Rotation is the controller's key or the NATS server's certificate and its
 * rotation, as osapi client pki key get or pki nats get prints it: the
 * current and the next fingerprint, and each agent that the switch waits
 * for.
 */
function Rotation({ kind }: { kind: "controller" | "nats" }) {
  const { canCall } = useAuth();
  const r = kinds[kind].rotation;
  // The key rotation has the fields of the certificate rotation, less two.
  const { data } = usePolling(
    async () =>
      unwrap<PKINATSCertRotation>(
        await r.read(),
        "Failed to fetch the rotation",
      ),
    [kind],
    { enabled: canCall(r.operation) },
  );
  if (!data) return null;
  return (
    <section className="pt-4">
      <SectionLabel>{r.title}</SectionLabel>
      <KVList
        pairs={[
          ["Current", <CopyField label="" value={data.current} />],
          ["Next", data.next && <CopyField label="" value={data.next} />],
          [
            "Requested",
            data.requested_at && <Time value={data.requested_at} />,
          ],
          ["Started", data.started_at && <Time value={data.started_at} />],
          [
            "Switch by",
            data.switch_by && <Time value={data.switch_by} absolute />,
          ],
          [
            "Refused",
            data.refused && <Text variant="error">{data.refused}</Text>,
          ],
        ]}
      />
      {data.agents?.length ? (
        <DataTable<PKINATSCertRotationAgent>
          rows={data.agents}
          getRowKey={(a) => a.machine_id}
          columns={[
            {
              header: "Agent",
              cell: (a) => (
                <TextLink to={`/agents/${encodeURIComponent(a.hostname)}`}>
                  {a.hostname}
                </TextLink>
              ),
            },
            { header: "Has next", cell: (a) => (a.has_next ? "yes" : "no") },
          ]}
        />
      ) : null}
    </section>
  );
}
