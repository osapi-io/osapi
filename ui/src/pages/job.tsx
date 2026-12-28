import { useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { Host } from "@/components/domain/host";
import { Timeline } from "@/components/domain/timeline";
import { JobView } from "@/components/domain/job-detail";
import { DetailPage } from "@/components/layout/detail-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { ActionButtons, type Action } from "@/components/ui/action-buttons";
import { Time } from "@/components/ui/time";
import { useAuth } from "@/hooks/use-auth";
import { useJob } from "@/hooks/use-job";
import { useTimeline } from "@/hooks/use-timeline";
import {
  deleteJobByID,
  retryJobByID,
} from "@/sdk/gen/job-management-api-job-operations/job-management-api-job-operations";
import { JobStatus } from "@/sdk/gen/schemas";

/**
 * JobPage is one job at /jobs/<id>, as osapi client job get prints it; its
 * timeline, from GET /api/timeline; then Raw. Retry runs the operation
 * again as a new job, for a job that failed or a dead letter; Delete
 * removes a job that failed. Each asks first, and shows only to a role
 * that may call it.
 */
export function JobPage() {
  const { id = "" } = useParams();
  const navigate = useNavigate();
  const { canCall } = useAuth();
  const [actionError, setActionError] = useState<string | null>(null);
  const job = useJob(id);
  const timeline = useTimeline({ job: id });

  if (!canCall("GetJobByID")) {
    return <PermissionDenied title="Job" what="the jobs" />;
  }

  const j = job.data;
  const failed =
    j?.status === JobStatus.failed || j?.status === JobStatus.partial_failure;
  const mono = <span className="font-mono">{id}</span>;

  const retry = async () => {
    setActionError(null);
    try {
      const res = await retryJobByID(id, {});
      if (res.status !== 201) throw new Error("Failed to retry the job");
      void navigate(`/jobs/${res.data.job_id}`);
    } catch (e) {
      setActionError(e instanceof Error ? e.message : String(e));
    }
  };
  const remove = async () => {
    setActionError(null);
    try {
      const res = await deleteJobByID(id);
      if (res.status !== 204) throw new Error("Failed to delete the job");
      void navigate("/jobs");
    } catch (e) {
      setActionError(e instanceof Error ? e.message : String(e));
    }
  };

  const actions: Action[] = [
    // A dead letter can go back to the queue whatever the status of its job.
    ...((failed || j?.dead_letter) && canCall("RetryJobByID")
      ? [
          {
            label: "Retry",
            primary: true,
            onSelect: retry,
            confirm: {
              title: "Retry job",
              message: (
                <>Run the operation of job {mono} again, as a new job?</>
              ),
              confirmLabel: "Retry",
            },
          },
        ]
      : []),
    ...(failed && canCall("DeleteJobByID")
      ? [
          {
            label: "Delete",
            danger: true,
            onSelect: remove,
            confirm: {
              title: "Delete job",
              message: <>Delete job {mono}? This cannot be undone.</>,
              confirmLabel: "Delete",
            },
          },
        ]
      : []),
  ];

  return (
    <DetailPage
      parent={{ label: "Jobs", to: "/jobs" }}
      title={j?.operation?.words || id}
      status={j?.status}
      subtitle={
        j && (
          <span className="flex flex-wrap items-center gap-x-2">
            <span className="font-mono text-code" title={id}>
              {id}
            </span>
            {j.target && (
              <>
                ·{" "}
                <Host
                  id={j.target}
                  name={j.target_host}
                  to={
                    j.target_host &&
                    `/agents/${encodeURIComponent(j.target_host)}`
                  }
                />
              </>
            )}
            {j.created && (
              <>
                · <Time value={j.created} />
              </>
            )}
          </span>
        )
      }
      actions={actions.length > 0 && <ActionButtons actions={actions} />}
      loading={job.loading}
      error={job.error}
      onRetry={job.refresh}
      actionError={actionError}
      raw={j}
      tabs={
        j
          ? [
              {
                id: "overview",
                label: "Overview",
                content: <JobView job={j} timeline={false} />,
              },
              {
                id: "timeline",
                label: "Timeline",
                content: (
                  <Timeline
                    items={timeline.items}
                    error={timeline.error}
                    caption="The events of the job, the request that made it, and its changes in the audit log"
                    empty="No events yet"
                  />
                ),
              },
            ]
          : []
      }
    />
  );
}
