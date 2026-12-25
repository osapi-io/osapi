import { useState } from "react";
import { Check, Copy } from "lucide-react";
import { IconButton } from "@/components/ui/icon-button";
import { Text } from "@/components/ui/text";

interface HostProps {
  /** A machine ID, a key that ends with one, or another target. */
  id: string;
  /** The hostname that the API gives next to id, when id names a machine. */
  name?: string;
}

/**
 * Host shows a machine ID as the hostname that the API gives next to it, with
 * the machine ID in its tooltip and a copy button. A value with no hostname,
 * such as _all or a hostname, shows as it is.
 */
export function Host({ id, name }: HostProps) {
  const [copied, setCopied] = useState(false);
  if (!name) return <Text variant="mono">{id}</Text>;

  return (
    <span className="inline-flex items-center gap-1">
      <Text variant="mono" title={id}>
        {name}
      </Text>
      <IconButton
        icon={copied ? Check : Copy}
        label={`Copy ${id}`}
        onClick={(e) => {
          e.stopPropagation();
          void navigator.clipboard.writeText(id);
          setCopied(true);
          setTimeout(() => setCopied(false), 1500);
        }}
      />
    </span>
  );
}
