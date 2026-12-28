import { StatusIcon } from "@/components/ui/status-icon";
import { Text } from "@/components/ui/text";
import { TextLink } from "@/components/ui/text-link";
import type { RowStatus } from "@/sdk/gen/schemas";

interface HostGroupHeaderProps {
  hostname: string;
  status: RowStatus;
  detail?: string;
}

export function HostGroupHeader({
  hostname,
  status,
  detail,
}: HostGroupHeaderProps) {
  return (
    <div className="flex items-center gap-2 bg-card/50 px-4 py-2">
      <StatusIcon status={status} />
      <TextLink
        to={`/agents/${encodeURIComponent(hostname)}`}
        className="font-semibold"
      >
        {hostname}
      </TextLink>
      {detail && <Text variant="muted">{detail}</Text>}
    </div>
  );
}
