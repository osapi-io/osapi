import { useState } from "react";
import { Check, Copy } from "lucide-react";
import { IconButton } from "@/components/ui/icon-button";
import { Text } from "@/components/ui/text";
import { hostnameOf, type Hostnames } from "@/hooks/use-hostnames";

interface HostProps {
  /** A machine ID, a key that ends with one, or another target. */
  id: string;
  names: Hostnames;
}

/**
 * Host shows a machine ID as the hostname of its host, with the machine ID in
 * its tooltip and a copy button. A value that is no known machine ID, such as
 * _all or a hostname, shows as it is.
 */
export function Host({ id, names }: HostProps) {
  const [copied, setCopied] = useState(false);
  const name = hostnameOf(names, id);
  if (name === undefined) return <Text variant="mono">{id}</Text>;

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
