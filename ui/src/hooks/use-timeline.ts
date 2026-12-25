import type { TimelineItem } from "@/components/domain/timeline";
import { useAuth } from "@/hooks/use-auth";
import { unwrap, usePolling } from "@/hooks/use-polling";
import { timelineItem } from "@/lib/timeline";
import type { GetTimelineParams, Timeline } from "@/sdk/gen/schemas";
import { getTimeline } from "@/sdk/gen/timeline-api-timeline/timeline-api-timeline";

/**
 * useTimeline is the timeline of one thing, such as { agent: "web-01" }:
 * the events of its records and the changes of it in the audit log, which
 * GET /api/timeline merges, newest first.
 *
 * shortcut: the first page only, 100 events; read the pages after it by
 * next when a thing has more.
 */
export function useTimeline(thing: GetTimelineParams, enabled = true) {
  const { canCall } = useAuth();
  const polled = usePolling(
    async () =>
      unwrap<Timeline>(await getTimeline(thing), "Failed to read the timeline"),
    [JSON.stringify(thing)],
    { enabled: enabled && canCall("GetTimeline") },
  );
  const items: TimelineItem[] = (polled.data?.items ?? []).map(timelineItem);
  return { items, error: polled.error, refresh: polled.refresh };
}
