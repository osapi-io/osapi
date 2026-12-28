import { CornerDownRight } from "lucide-react";
import { SectionLabel } from "@/components/ui/section-label";
import { Text } from "@/components/ui/text";
import { TextLink } from "@/components/ui/text-link";
import { formatDurationMs } from "@/lib/format";
import { stepLabel, stepRows, type HostSteps } from "@/lib/steps";
import type { Step } from "@/sdk/gen/schemas";

/**
 * StepTree is the calls that a method made on one host: each step as
 * behavior.method, under the step that called it, with whether it changed
 * the host, its error and how long it ran. Work that the root broker ran is
 * a leaf marked root:, with what it acted on.
 */
function StepTree({ steps }: { steps: Step[] }) {
  return (
    <ul className="space-y-0.5 text-xs">
      {stepRows(steps).map(({ depth, step, path }) => (
        <li
          key={path}
          className="flex items-center gap-2"
          style={{ paddingLeft: `${depth * 1.25}rem` }}
        >
          {depth > 0 && (
            <CornerDownRight className="h-3 w-3 shrink-0 text-text-muted/60" />
          )}
          <span
            className={
              step.root
                ? "font-mono text-status-pending"
                : "font-mono text-text"
            }
            title={
              step.root
                ? `${step.behavior} ran as root for ${step.requester ?? step.behavior}`
                : undefined
            }
          >
            {stepLabel(step)}
          </span>
          {step.error ? (
            <span className="text-status-error">failed: {step.error}</span>
          ) : (
            step.changed && <span className="text-status-applied">changed</span>
          )}
          <span className="text-text-muted">
            {formatDurationMs(step.duration_ms)}
          </span>
        </li>
      ))}
    </ul>
  );
}

/**
 * ChainSection is the chain of calls on each host, as osapi client job get
 * and audit get print it: the tree of each host, or the chain lines when no
 * host has a tree. The job view and the audit view both show it.
 */
export function ChainSection({
  hosts,
  lines,
}: {
  hosts: HostSteps[];
  lines?: string[];
}) {
  if (hosts.length > 0) {
    return (
      <div>
        <SectionLabel>Chain</SectionLabel>
        <div className="space-y-2">
          {hosts.map((c) => (
            <div key={c.hostname}>
              <p className="mb-0.5">
                <TextLink
                  to={`/agents/${encodeURIComponent(c.hostname)}`}
                  className="font-mono"
                >
                  {c.hostname}
                </TextLink>
              </p>
              <StepTree steps={c.steps} />
            </div>
          ))}
        </div>
      </div>
    );
  }
  if ((lines ?? []).length === 0) {
    return null;
  }

  return (
    <div>
      <SectionLabel>Chain</SectionLabel>
      {lines?.map((line) => (
        <Text key={line} variant="mono" as="p">
          {line}
        </Text>
      ))}
    </div>
  );
}
