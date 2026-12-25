import { useEffect, useState } from "react";
import { useParams } from "react-router-dom";
import type { TraceNode, TraceResponse } from "@/sdk/gen/schemas";
import { getTrace } from "@/sdk/gen/telemetry-api-telemetry/telemetry-api-telemetry";
import { DetailPage } from "@/components/layout/detail-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { Checkbox } from "@/components/ui/checkbox";
import { DataTable } from "@/components/ui/data-table";
import { StatusBadge } from "@/components/ui/status-badge";
import { Text } from "@/components/ui/text";
import { useAuth } from "@/hooks/use-auth";
import { useStatus } from "@/hooks/use-status";
import { formatDuration, formatTime } from "@/lib/format";

// TraceRow is one span of the tree the API answers, with the tree lines
// before its name and the place of its bar in the timing column.
interface TraceRow {
  node: TraceNode;
  // lines are the tree lines before the name, such as "│  └─ ".
  lines: string;
  // offset and width place the span's bar, as fractions of the trace.
  offset: number;
  width: number;
}

const startOf = (n: TraceNode) => new Date(n.span.start_time).getTime();

// barColor is the color of a span's bar, in the tone of its status.
const barColor = {
  ready: "bg-primary",
  muted: "bg-primary",
  pending: "bg-status-pending",
  error: "bg-status-error",
} as const;

// flatten is the rows of the span tree, each child under its parent, in
// the order the API gives them.
function flatten(
  nodes: TraceNode[],
  lead = "",
  root = true,
): [TraceNode, string][] {
  return nodes.flatMap((n, i): [TraceNode, string][] => {
    const last = i === nodes.length - 1;
    const mark = root ? "" : last ? "└─ " : "├─ ";
    const under = root ? "" : last ? "   " : "│  ";
    return [
      [n, lead + mark],
      ...flatten(n.children ?? [], lead + under, false),
    ];
  });
}

/**
 * TracePage is one trace at /traces/<id>, read through the controller: the
 * span tree of the request, each process and each call with its time, as
 * its Overview, and the JSON of the answer as Raw.
 */
export function TracePage() {
  const { canCall } = useAuth();
  const statusColor = useStatus();
  const { id = "" } = useParams();
  const [showNATS, setShowNATS] = useState(false);
  // result is the answer for one trace ID. While the ID in the URL has no
  // answer yet, the page is loading.
  const [result, setResult] = useState<{
    id: string;
    trace?: TraceResponse;
    error?: string;
  } | null>(null);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    if (!id) return;
    let mounted = true;
    // A failed read keeps the trace that the page last had for this ID.
    const fail = (error: string) =>
      setResult((prev) => ({
        id,
        trace: prev?.id === id ? prev.trace : undefined,
        error,
      }));
    getTrace(id, { all: showNATS })
      .then((r) => {
        if (!mounted) return;
        if (r.status === 200) {
          setResult({ id, trace: r.data as TraceResponse });
        } else {
          fail(r.data.error ?? "Failed to read the trace");
        }
      })
      .catch((e) => {
        if (mounted) {
          fail(e instanceof Error ? e.message : "Failed to read the trace");
        }
      });
    return () => {
      mounted = false;
    };
  }, [id, showNATS, attempt]);

  if (!canCall("GetTrace")) {
    return <PermissionDenied title="Traces" what="traces" />;
  }

  const current = result?.id === id ? result : null;
  const trace = current?.trace ?? null;

  // The API answers the tree, the summary, and the status and the duration
  // of each span; the page only lays out the rows and the bar of each span
  // against the whole trace.
  const flat = trace ? flatten(trace.spans) : [];
  const start = trace?.started ? new Date(trace.started).getTime() : 0;
  const end = Math.max(
    start,
    ...flat.map(([n]) => startOf(n) + n.span.duration_ms),
  );
  const total = Math.max(end - start, 1);
  const rows: TraceRow[] = flat.map(([n, lines]) => ({
    node: n,
    lines,
    offset: (startOf(n) - start) / total,
    width: Math.max(n.span.duration_ms / total, 0.005),
  }));
  const natsCount = trace?.nats_calls ?? 0;
  const failed = trace?.failed_spans ?? 0;

  return (
    <DetailPage
      parent={{ label: "Traces", to: "/traces" }}
      title={id}
      subtitle={
        trace &&
        [
          `started ${formatTime(trace.started)}`,
          formatDuration(trace.duration),
          (trace.services ?? []).join(", "),
          failed > 0 && `${failed} failed ${failed === 1 ? "span" : "spans"}`,
        ]
          .filter(Boolean)
          .join(" · ")
      }
      loading={!current}
      error={current?.error}
      onRetry={() => setAttempt((n) => n + 1)}
      raw={trace ?? undefined}
      tabs={
        trace
          ? [
              {
                id: "overview",
                label: "Overview",
                count: rows.length,
                content: (
                  <>
                    {(natsCount > 0 || showNATS) && (
                      <div className="mb-3">
                        <Checkbox
                          id="show-nats"
                          checked={showNATS}
                          onChange={(e) => setShowNATS(e.target.checked)}
                          label={
                            showNATS
                              ? "Show the NATS calls, the bookkeeping of the job queue"
                              : `Show ${natsCount} NATS calls (${trace.nats_time}), the bookkeeping of the job queue`
                          }
                        />
                      </div>
                    )}
                    <DataTable
                      rows={rows}
                      getRowKey={(r) => r.node.span.span_id}
                      columns={[
                        {
                          header: "Status",
                          cell: (r: TraceRow) => (
                            <StatusBadge status={r.node.status} />
                          ),
                        },
                        {
                          header: "Span",
                          cell: (r: TraceRow) => (
                            <span className="whitespace-pre font-mono">
                              <span className="text-text-muted">{r.lines}</span>
                              <span className="font-semibold text-text">
                                {r.node.name}
                              </span>
                              {r.node.clock_skew && (
                                <span
                                  className="ml-2 text-status-pending"
                                  title={`This span started ${r.node.clock_skew} before its parent, so the clock of its host is behind. It and the spans under it are moved to the parent's start.`}
                                >
                                  clock −{r.node.clock_skew}
                                </span>
                              )}
                            </span>
                          ),
                        },
                        {
                          header: "On",
                          cell: (r: TraceRow) => (
                            <Text variant="mono">{r.node.on}</Text>
                          ),
                        },
                        {
                          header: "Duration",
                          align: "right",
                          cell: (r: TraceRow) => (
                            <span className="whitespace-nowrap text-text-muted">
                              {formatDuration(r.node.duration)}
                            </span>
                          ),
                        },
                        {
                          header: "Timing",
                          className: "w-48",
                          cell: (r: TraceRow) => (
                            <div className="relative h-2 w-48 rounded bg-white/5">
                              <div
                                className={`absolute h-2 rounded ${barColor[statusColor.variant(r.node.status)]}`}
                                style={{
                                  left: `${r.offset * 100}%`,
                                  width: `${r.width * 100}%`,
                                }}
                              />
                            </div>
                          ),
                        },
                        {
                          header: "Detail",
                          cell: (r: TraceRow) => (
                            <span
                              className="block max-w-md truncate font-mono text-code text-text-muted"
                              title={r.node.detail}
                            >
                              {r.node.detail}
                            </span>
                          ),
                        },
                      ]}
                    />
                  </>
                ),
              },
            ]
          : []
      }
    />
  );
}
