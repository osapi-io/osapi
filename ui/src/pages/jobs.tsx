import { useSearchParams } from "react-router-dom";
import { Host } from "@/components/domain/host";
import { ListPage } from "@/components/layout/list-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { Time } from "@/components/ui/time";
import { useAuth } from "@/hooks/use-auth";
import { useHostnames } from "@/hooks/use-hostnames";
import { unwrap, usePolling } from "@/hooks/use-polling";
import { useVimScroll } from "@/hooks/use-vim-scroll";
import { operationWords } from "@/lib/format";
import { patchParams } from "@/lib/search-params";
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
// shortcut: the API pages no dead letters, so the tab shows the newest 100;
// page them when the API takes an offset.
const DEAD_LETTERS = 100;

/** The operation of a job in plain words, with its name in the tooltip. */
function Operation({ type }: { type?: string }) {
  return (
    <span title={type}>
      {type ? operationWords(type) : "Unknown operation"}
    </span>
  );
}

/**
 * Jobs is the job queue and its history, and the dead letters as a tab. A
 * chip for each status, with its count, sets ?status=; ?view=deadletters
 * opens the tab. A row opens the page of the job, which has its actions.
 */
export function Jobs() {
  useVimScroll();
  const { canCall } = useAuth();
  const { names } = useHostnames();
  const [params, setParams] = useSearchParams();
  const status = params.get("status") ?? "";
  const view = params.get("view") === "deadletters" ? "deadletters" : "jobs";
  const offset = Number(params.get("offset")) || 0;

  const jobs = usePolling(
    async () =>
      unwrap<ListJobsResponse>(
        await getJobs({
          limit: PAGE_SIZE,
          offset,
          ...(status ? { status: status as JobStatus } : {}),
        }),
        "Failed to fetch jobs",
      ),
    [offset, status],
    { enabled: canCall("GetJobs") },
  );
  // The dead letters are read on each view, for the count of their tab.
  const deadLetters = usePolling(
    async () =>
      unwrap<DeadLetterList>(
        await listDeadLetters({ limit: DEAD_LETTERS }),
        "Failed to fetch the dead letters",
      ),
    [],
    { enabled: canCall("ListDeadLetters") },
  );

  if (!canCall("GetJobs")) {
    return <PermissionDenied title="Jobs" what="jobs" />;
  }

  const total = jobs.data?.total_items ?? 0;
  const tabs = canCall("ListDeadLetters")
    ? {
        tabs: [
          { id: "jobs", label: "Jobs", count: jobs.data ? total : undefined },
          {
            id: "deadletters",
            label: "Dead letters",
            count: deadLetters.data?.total_items,
          },
        ],
        active: view,
        onChange: (id: string) =>
          setParams((p) =>
            patchParams(p, { view: id === "jobs" ? "" : id, offset: 0 }),
          ),
      }
    : undefined;
  const target = (id?: string) => <Host id={id || "-"} names={names} />;

  if (view === "deadletters" && tabs) {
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
        name={(dl) => <Operation type={dl.operation?.type} />}
        to={(dl) => (dl.job_id ? `/jobs/${dl.job_id}` : undefined)}
        empty="No dead letters: each job reached an agent."
        columns={[
          { header: "Target", cell: (dl) => target(dl.target) },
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
      />
    );
  }

  return (
    <ListPage<Job>
      title="Jobs"
      description="The job queue and its history, the newest first."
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
      name={(job) => <Operation type={job.operation?.type} />}
      to={(job) => (job.id ? `/jobs/${job.id}` : undefined)}
      columns={[
        // The target the request gave; a job stored before targets were
        // kept has only the host that answered.
        { header: "Target", cell: (job) => target(job.target ?? job.hostname) },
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
