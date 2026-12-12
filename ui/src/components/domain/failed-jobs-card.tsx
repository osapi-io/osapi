import { Link } from "react-router-dom";
import { Count } from "@/components/ui/count";
import { StatCard } from "@/components/ui/stat-card";
import type { JobStats } from "@/sdk/gen/schemas";

interface FailedJobsCardProps {
  jobs: JobStats;
  /** Whether the role may read the jobs: then each count is a link. */
  canList: boolean;
}

/**
 * FailedJobsCard counts the failed jobs only. A read that found no item is
 * an answer, not a failure: its detail counts the not_found jobs apart,
 * with a link to them.
 */
export function FailedJobsCard({ jobs, canList }: FailedJobsCardProps) {
  const notFound = (
    <Count n={jobs.not_found} kind="not_found" label="not found" />
  );
  return (
    <StatCard
      label="Failed jobs"
      to={canList ? "/admin/jobs?status=failed" : undefined}
      value={<Count n={jobs.failed} kind="failed" bare />}
      detail={
        <>
          of {jobs.total}: <Count n={jobs.completed} kind="completed" />,{" "}
          <Count n={jobs.submitted} kind="submitted" />,{" "}
          {canList ? (
            <Link
              to="/admin/jobs?status=not_found"
              className="relative z-10 hover:underline"
            >
              {notFound}
            </Link>
          ) : (
            notFound
          )}
        </>
      }
    />
  );
}
