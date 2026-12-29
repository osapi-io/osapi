import { useSearchParams } from "react-router-dom";
import { Host } from "@/components/domain/host";
import { ListPage } from "@/components/layout/list-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { Time } from "@/components/ui/time";
import { useAuth } from "@/hooks/use-auth";
import { unwrap, usePolling } from "@/hooks/use-polling";
import { useVimScroll } from "@/hooks/use-vim-scroll";
import { patchParams } from "@/lib/search-params";
import { jobDone } from "@/lib/steps";
import {
  getJobs,
  listDeadLetters,
} from "@/sdk/gen/job-management-api-job-operations/job-management-api-job-operations";
import type {
  DeadLetter,
  DeadLetterList,
  JobStatus,
  ListJobsResponse,
} from "@/sdk/gen/schemas";

/** A job as the list gives it. */
type Job = NonNullable<ListJobsResponse["items"]>[number];

const PAGE_SIZE = 20;

/** The operation of a job in the words of the API, with its type in the tooltip. */
function Operation({ op }: { op?: { type: string; words: string } }) {
  return <span title={op?.type}>{op?.words || "Unknown operation"}</span>;
}

/**
 * Jobs is the job queue and its history, the writes and the dead letters as
 * tabs. A chip for each status, with its count, sets ?status=;
 * ?view=writes and ?view=deadletters open the tabs. A row opens the page of
 * the job, which has its actions, or the page of the dead letter.
 */
export function Jobs() {
  useVimScroll();
  const { canCall } = useAuth();
  const [params, setParams] = useSearchParams();
  const status = params.get("status") ?? "";
  const v = params.get("view");
  const view = v === "writes" || v === "deadletters" ? v : "jobs";
  // Writes lists only the jobs that change a host, as job list --writes
  // does: the reads of the pending changes of each host fill the list.
  const writes = view === "writes";
  const offset = Number(params.get("offset")) || 0;

  const jobs = usePolling(
    async () =>
      unwrap<ListJobsResponse>(
        await getJobs({
          limit: PAGE_SIZE,
          offset,
          ...(status ? { status: status as JobStatus } : {}),
          ...(writes ? { writes } : {}),
        }),
        "Failed to fetch jobs",
      ),
    [offset, status, writes],
    { enabled: canCall("GetJobs") },
  );
  // The dead letters are read on each view, for the count of their tab.
  const deadLetters = usePolling(
    async () =>
      unwrap<DeadLetterList>(
        await listDeadLetters({ limit: PAGE_SIZE, offset }),
        "Failed to fetch the dead letters",
      ),
    [offset],
    { enabled: canCall("ListDeadLetters") },
  );

  if (!canCall("GetJobs")) {
    return <PermissionDenied title="Jobs" what="jobs" />;
  }

  const total = jobs.data?.total_items ?? 0;
  const deadTab = canCall("ListDeadLetters");
  const tabs = {
    tabs: [
      {
        id: "jobs",
        label: "Jobs",
        count: jobs.data && !writes ? total : undefined,
      },
      {
        id: "writes",
        label: "Writes",
        count: jobs.data && writes ? total : undefined,
      },
      ...(deadTab
        ? [
            {
              id: "deadletters",
              label: "Dead letters",
              count: deadLetters.data?.total_items,
            },
          ]
        : []),
    ],
    active: view,
    onChange: (id: string) =>
      setParams((p) =>
        patchParams(p, { view: id === "jobs" ? "" : id, offset: 0 }),
      ),
  };
  const target = (id?: string, name?: string) => (
    <Host
      id={id || "-"}
      name={name}
      to={name && `/agents/${encodeURIComponent(name)}`}
    />
  );

  if (view === "deadletters" && deadTab) {
    return (
      <ListPage<DeadLetter>
        title="Jobs"
        description="Dead letters: jobs that used up their retries, the newest first."
        tabs={tabs}
        loading={deadLetters.loading}
        error={deadLetters.error}
        onRetry={deadLetters.refresh}
        rows={deadLetters.data?.items ?? []}
        getRowKey={(dl) => String(dl.seq)}
        status={() => "failed"}
        statusTitle={(dl) => dl.error}
        nameHeader="Operation"
        name={(dl) => <Operation op={dl.operation} />}
        to={(dl) => `/deadletters/${dl.seq}`}
        empty="No dead letters: each job reached an agent."
        columns={[
          {
            header: "Target",
            cell: (dl) => target(dl.target, dl.target_host),
          },
          { header: "Deliveries", cell: (dl) => dl.deliveries },
          {
            header: "Error",
            cell: (dl) => (
              <span
                className="block max-w-xs truncate text-text-muted"
                title={dl.error}
              >
                {dl.error || "-"}
              </span>
            ),
          },
          { header: "Time", cell: (dl) => <Time value={dl.time} /> },
        ]}
        page={{ limit: PAGE_SIZE, total: deadLetters.data?.total_items ?? 0 }}
      />
    );
  }

  return (
    <ListPage<Job>
      title="Jobs"
      description={
        writes
          ? "The jobs that change a host, the newest first."
          : "The job queue and its history, the newest first."
      }
      filter={{
        options: Object.entries(jobs.data?.status_counts ?? {}).map(
          ([value, count]) => ({ value, count }),
        ),
        // The counts are of all the jobs, whatever the filter.
        total: Object.values(jobs.data?.status_counts ?? {}).reduce(
          (sum, n) => sum + n,
          0,
        ),
      }}
      tabs={tabs}
      loading={jobs.loading}
      error={jobs.error}
      onRetry={jobs.refresh}
      rows={jobs.data?.items ?? []}
      getRowKey={(job) => job.id ?? ""}
      status={(job) => job.status ?? "unknown"}
      nameHeader="Operation"
      name={(job) => <Operation op={job.operation} />}
      to={(job) => (job.id ? `/jobs/${job.id}` : undefined)}
      columns={[
        // The target the request gave; a job stored before targets were
        // kept has only the host that answered.
        {
          header: "Target",
          cell: (job) => target(job.target ?? job.hostname, job.target_host),
        },
        { header: "Done", cell: (job) => jobDone(job) ?? "-" },
        { header: "Created", cell: (job) => <Time value={job.created} /> },
        {
          header: "Job",
          cell: (job) => (
            <span
              className="font-mono text-code text-text-muted"
              title={job.id}
            >
              {job.id?.slice(0, 8)}
            </span>
          ),
        },
      ]}
      page={{ limit: PAGE_SIZE, total }}
    />
  );
}
