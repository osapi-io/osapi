import { Host } from "@/components/domain/host";
import type { JobDetailResponse } from "@/sdk/gen/schemas";
import { Badge } from "@/components/ui/badge";
import { IdBadge } from "@/components/ui/id-badge";
import { KVList } from "@/components/ui/kv-list";
import { DataTable } from "@/components/ui/data-table";
import { SectionLabel } from "@/components/ui/section-label";
import { Text } from "@/components/ui/text";
import { TextLink } from "@/components/ui/text-link";
import { formatDuration, formatTime, summarize, yesNo } from "@/lib/format";
import { hostSteps, jobDone, jobHosts } from "@/lib/steps";
import { ChainSection } from "@/components/domain/step-tree";
import { ChevronDown, ChevronRight, Loader2 } from "lucide-react";
import { useStatus } from "@/hooks/use-status";
import { useJobDetail } from "@/hooks/use-job-detail";

interface JobDetailProps {
  jobId: string;
  /** Render as the clickable pill in the header */
  inline?: boolean;
  /** Render as the full-width expandable panel */
  panel?: boolean;
}

export function JobDetail({ jobId, inline, panel }: JobDetailProps) {
  const { expanded, toggle, job, loading, error } = useJobDetail(jobId);

  // Inline mode: clickable pill
  if (inline) {
    return (
      <IdBadge interactive onClick={toggle}>
        {loading ? (
          <Loader2 className="h-3 w-3 animate-spin" />
        ) : expanded ? (
          <ChevronDown className="h-3 w-3" />
        ) : (
          <ChevronRight className="h-3 w-3" />
        )}
        job {jobId}
      </IdBadge>
    );
  }

  // Panel mode: full-width expandable detail
  if (panel) {
    if (!expanded) return null;

    if (error) {
      return (
        <div className="border-b border-border/40 px-4 py-2">
          <Text variant="error" as="p">
            {error}
          </Text>
        </div>
      );
    }

    if (!job) return null;

    return (
      <div className="border-b border-border/40 bg-surface px-4 py-3">
        <JobView job={job} />
      </div>
    );
  }

  return null;
}

// The sections of a job line up. Each list has a label column of at least
// 6rem, which a longer label, such as a field of a result, makes wider. The
// tables of hosts have the same widths of columns.
const labels = "grid-cols-[minmax(6rem,max-content)_1fr]";
const hostWidth = "w-1/4";
const statusWidth = "w-1/5";
const thirdWidth = "w-1/5";

/** The fields of an object as key-value pairs, as the CLI's printObject prints them. */
function ObjectKV({ v }: { v: unknown }) {
  const pairs: [string, string][] =
    v && typeof v === "object" && !Array.isArray(v)
      ? Object.keys(v)
          .sort()
          .map((k) => [k, summarize((v as Record<string, unknown>)[k])])
      : [["Value", summarize(v)]];
  return <KVList pairs={pairs} className={labels} />;
}

/**
 * JobView is one job, as osapi client job get prints it: the job, its
 * request, the agents' responses and states, the chain of calls on each
 * host, the timeline and the result.
 * The Jobs page and the job panel of a step's result on the Plans page both show it.
 */
export function JobView({
  job,
  timeline = true,
}: {
  job: JobDetailResponse;
  /** The Timeline table; the job page has the events in its Timeline tab. */
  timeline?: boolean;
}) {
  const statusColor = useStatus();
  // The API sorts both by hostname.
  const states = job.agent_states ?? [];
  const responses = job.responses ?? [];

  return (
    <div className="space-y-3">
      <div>
        <SectionLabel>Job</SectionLabel>
        <KVList
          className={labels}
          pairs={[
            ["Job ID", <span className="font-mono">{job.id}</span>],
            [
              "Status",
              <Badge variant={statusColor.variant(job.status)}>
                {job.status}
              </Badge>,
            ],
            [
              "Target",
              job.target && (
                <Host
                  id={job.target}
                  name={job.target_host}
                  to={
                    job.target_host &&
                    `/agents/${encodeURIComponent(job.target_host)}`
                  }
                />
              ),
            ],
            ["Done", jobDone(job)],
            ["Hosts", jobHosts(job).join(", ")],
            ["Created", job.created && formatTime(job.created)],
            ["Updated", job.updated_at && formatTime(job.updated_at)],
            ["Changed", yesNo(job.changed)],
            [
              "Error",
              job.error && (
                <span className="text-status-error">{job.error}</span>
              ),
            ],
          ]}
        />
      </div>

      {job.operation && (
        <div>
          <SectionLabel>Request</SectionLabel>
          <ObjectKV v={job.operation} />
        </div>
      )}

      {responses.length > 0 && (
        <div>
          <SectionLabel>Agent Responses</SectionLabel>
          <DataTable
            rows={responses}
            getRowKey={(r) => r.hostname}
            columns={[
              {
                header: "Hostname",
                className: hostWidth,
                cell: (r) => (
                  <TextLink to={`/agents/${encodeURIComponent(r.hostname)}`}>
                    {r.hostname}
                  </TextLink>
                ),
              },
              {
                header: "Status",
                className: statusWidth,
                cell: (r) => (
                  <Badge variant={statusColor.variant(r.status)}>
                    {r.status}
                  </Badge>
                ),
              },
              // As the CLI's CHANGED column: left out when no host has a
              // value, and empty for a host with none.
              ...(responses.some((r) => r.changed != null)
                ? [
                    {
                      header: "Changed",
                      className: thirdWidth,
                      cell: (r: (typeof responses)[number]) =>
                        r.changed == null ? "" : yesNo(r.changed),
                    },
                  ]
                : []),
              {
                header: "Data",
                className: thirdWidth,
                cell: (r) => summarize(r.data),
              },
              {
                header: "Error",
                cell: (r) => (
                  <span className="text-status-error">{r.error}</span>
                ),
              },
            ]}
          />
        </div>
      )}

      <ChainSection hosts={hostSteps(job)} lines={job.chain} />

      {states.length > 0 && (
        <div>
          <SectionLabel>Agent States</SectionLabel>
          <DataTable
            rows={states}
            getRowKey={(st) => st.hostname}
            columns={[
              {
                header: "Hostname",
                className: hostWidth,
                cell: (st) => (
                  <TextLink to={`/agents/${encodeURIComponent(st.hostname)}`}>
                    {st.hostname}
                  </TextLink>
                ),
              },
              {
                header: "Status",
                className: statusWidth,
                cell: (st) => (
                  <Badge variant={statusColor.variant(st.status)}>
                    {st.status}
                  </Badge>
                ),
              },
              {
                header: "Duration",
                className: thirdWidth,
                cell: (st) => (
                  <span className="text-text-muted">
                    {formatDuration(st.duration)}
                  </span>
                ),
              },
              {
                header: "Error",
                cell: (st) => (
                  <span className="text-status-error">{st.error}</span>
                ),
              },
            ]}
          />
        </div>
      )}

      {timeline && (
        <div>
          <SectionLabel>Timeline</SectionLabel>
          <DataTable
            rows={job.timeline ?? []}
            getRowKey={(e) => `${e.timestamp}-${e.event}-${e.hostname ?? ""}`}
            columns={[
              {
                header: "Timestamp",
                cell: (e) => (
                  <span className="text-text-muted">
                    {formatTime(e.timestamp)}
                  </span>
                ),
              },
              {
                header: "Event",
                cell: (e) => (
                  <Badge variant={statusColor.variant(e.event)}>
                    {e.event}
                  </Badge>
                ),
              },
              {
                header: "Hostname",
                cell: (e) =>
                  e.hostname && (
                    <TextLink to={`/agents/${encodeURIComponent(e.hostname)}`}>
                      {e.hostname}
                    </TextLink>
                  ),
              },
              { header: "Message", cell: (e) => e.message },
              {
                header: "Error",
                cell: (e) => (
                  <span className="text-status-error">{e.error}</span>
                ),
              },
            ]}
          />
        </div>
      )}

      {job.result !== undefined && job.result !== null && (
        <div>
          <SectionLabel>Result</SectionLabel>
          <ObjectKV v={job.result} />
        </div>
      )}
    </div>
  );
}
