import { useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { Host } from "@/components/domain/host";
import { Timeline, type TimelineItem } from "@/components/domain/timeline";
import { JobView } from "@/components/domain/job-detail";
import { DetailPage } from "@/components/layout/detail-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { ActionButtons, type Action } from "@/components/ui/action-buttons";
import { Time } from "@/components/ui/time";
import { useAuth } from "@/hooks/use-auth";
import { useHostnames } from "@/hooks/use-hostnames";
import { useJob } from "@/hooks/use-job";
import { unwrap, usePolling } from "@/hooks/use-polling";
import { enumLabel, operationWords } from "@/lib/format";
import {
  deleteJobByID,
  listDeadLetters,
  retryJobByID,
} from "@/sdk/gen/job-management-api-job-operations/job-management-api-job-operations";
import {
  JobStatus,
  type DeadLetterList,
  type JobDetailResponseTimelineItem,
} from "@/sdk/gen/schemas";

/**
 * jobEventItem is an event of the timeline of a job as a line of a
 * timeline: the agent of the host for the result of a host, else the
 * system; the message; the event as the badge.
 */
function jobEventItem(
  ev: JobDetailResponseTimelineItem,
  i: number,
): TimelineItem {
  return {
    id: `${ev.timestamp ?? ""} ${ev.event ?? ""} ${ev.hostname ?? ""} ${i}`,
    at: ev.timestamp ?? "",
    who: ev.hostname ? `agent ${ev.hostname}` : "system",
    what: ev.message ?? enumLabel(ev.event ?? "event"),
    status: ev.error ? "error" : ev.event,
    label: ev.event && enumLabel(ev.event),
    error: ev.error,
    details: ev,
  };
}

/**
 * JobPage is one job at /jobs/<id>, as osapi client job get prints it; its
 * timeline, from the events of the job and the audit log; then Raw. Retry runs the operation again as a new job, for a job that failed
 * or a dead letter; Delete removes a job that failed. Each asks first, and
 * shows only to a role that may call it.
 */
export function JobPage() {
  const { id = "" } = useParams();
  const navigate = useNavigate();
  const { canCall } = useAuth();
  const { names } = useHostnames();
  const [actionError, setActionError] = useState<string | null>(null);
  const job = useJob(id);
  // A dead letter can go back to the queue whatever the status of its job.
  // shortcut: only the newest 100 dead letters; read the dead letter of
  // the job when the API has that read.
  const dead = usePolling(
    async () =>
      unwrap<DeadLetterList>(
        await listDeadLetters({ limit: 100 }),
        "Failed to fetch the dead letters",
      ).items.some((dl) => dl.job_id === id),
    [id],
    {
      enabled: canCall("ListDeadLetters") && canCall("RetryJobByID"),
      intervalMs: 0,
    },
  );

  if (!canCall("GetJobByID")) {
    return <PermissionDenied title="Job" what="the jobs" />;
  }

  const j = job.data;
  const failed =
    j?.status === JobStatus.failed || j?.status === JobStatus.partial_failure;
  const mono = <span className="font-mono">{id}</span>;
  // The events of the job; Timeline adds its retries and deletes,
  // from the audit log.
  const events = (j?.timeline ?? []).map(jobEventItem);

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
    ...((failed || dead.data) && canCall("RetryJobByID")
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
      title={j?.operation?.type ? operationWords(j.operation.type) : id}
      status={j?.status}
      subtitle={
        j && (
          <span className="flex flex-wrap items-center gap-x-2">
            <span className="font-mono text-code" title={id}>
              {id}
            </span>
            {j.target && (
              <>
                · <Host id={j.target} names={names} />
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
                content: <JobView job={j} names={names} timeline={false} />,
              },
              {
                id: "timeline",
                label: "Timeline",
                content: (
                  <Timeline
                    items={events}
                    auditPath={`job/${id}`}
                    caption="The events of the job, and its retries and deletes by people"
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
