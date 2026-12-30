import { useState } from "react";
import { Check, Loader2, X } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Text } from "@/components/ui/text";
import { Time } from "@/components/ui/time";
import { useStatus } from "@/hooks/use-status";
import type { ExtensionApproval, ExtensionPowers } from "@/sdk/gen/schemas";
import {
  approveExtension,
  denyExtension,
} from "@/sdk/gen/extension-api-extension/extension-api-extension";

interface ExtensionApprovalCardProps {
  entry: ExtensionApproval;
  /** The viewer has extension:approve. */
  canDecide: boolean;
  onRefresh?: () => void;
}

// The powers of a part, in the order and the words of osapi client
// extension approval get.
const powers: [keyof ExtensionPowers, string][] = [
  ["reads_files", "Reads files"],
  ["writes", "Writes"],
  ["runs", "Runs"],
  ["runs_as_root", "Runs as root"],
  ["capabilities", "Capabilities"],
  ["relaxes", "Relaxes"],
  ["groups", "Groups"],
  ["privileged_steps", "Privileged steps"],
  ["root_equivalent", "Root equivalent"],
  ["confined", "Confined"],
  ["routes", "Routes"],
  ["permissions", "Permissions"],
  ["sends_audit_log", "Sends audit log"],
  ["stores_secrets", "Stores secrets"],
];

/**
 * ExtensionApprovalCard is an entry of the approval list that waits: the
 * module at its version, who asked and when, and each extension of the
 * module with the powers that it declares. An admin approves it, or denies
 * it with a reason, as the card of a host that asks to join admits or
 * rejects it.
 */
export function ExtensionApprovalCard({
  entry,
  canDecide,
  onRefresh,
}: ExtensionApprovalCardProps) {
  const statusColor = useStatus();
  const [denying, setDenying] = useState(false);
  const [reason, setReason] = useState("");
  const [acting, setActing] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const send = async (what: "approve" | "deny") => {
    setActing(true);
    setError(null);
    try {
      const resp =
        what === "approve"
          ? await approveExtension(entry.id)
          : await denyExtension(entry.id, { reason: reason.trim() });
      if (resp.status === 204) {
        setDenying(false);
        onRefresh?.();
      } else {
        setError((resp.data as { error?: string })?.error ?? `${what} failed`);
      }
    } catch {
      setError(`${what} failed`);
    }
    setActing(false);
  };

  const title = `${entry.module}@${entry.module_version}`;
  return (
    <Card className="flex flex-col">
      <CardHeader>
        <CardTitle className="truncate font-mono" title={title}>
          {title}
        </CardTitle>
        <Badge variant={statusColor.variant(entry.state)} className="ml-auto">
          {entry.state}
        </Badge>
      </CardHeader>
      <CardContent className="flex flex-1 flex-col gap-2">
        <Text variant="muted" as="p">
          Requested by {entry.requested_by}
          {entry.requested_at && (
            <>
              {" "}
              <Time value={entry.requested_at} />
            </>
          )}{" "}
          · request {entry.id}
        </Text>
        {entry.parts.map((p) => (
          <div key={p.name} className="space-y-0.5">
            <p className="text-small font-medium">
              {p.name}{" "}
              <span className="font-normal text-text-muted">{p.kind}</span>
            </p>
            {powers.some(([k]) => p.powers[k]?.length) ? (
              <dl className="grid grid-cols-[auto_1fr] gap-x-3 text-small">
                {powers
                  .filter(([k]) => p.powers[k]?.length)
                  .map(([k, label]) => (
                    <div key={k} className="contents">
                      <dt className="text-text-muted">{label}</dt>
                      <dd className="font-mono break-all">
                        {p.powers[k]!.join(", ")}
                      </dd>
                    </div>
                  ))}
              </dl>
            ) : (
              <Text variant="muted" as="p">
                It declares no power.
              </Text>
            )}
          </div>
        ))}
        <Text variant="muted" as="p">
          An approval covers this module at this version with its hash, and
          these powers. On a host, the policy of the agent holds the code to
          them, and the domain and the profile of each Confined call hold that
          call. Relaxes and Root equivalent let the code do more than its files
          and programs.
        </Text>

        {denying && (
          <Input
            autoFocus
            aria-label="Reason"
            placeholder="Reason, which the deny list shows"
            maxLength={1024}
            value={reason}
            onChange={(e) => setReason(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && reason.trim()) void send("deny");
              if (e.key === "Escape") setDenying(false);
            }}
          />
        )}
        {error && (
          <Text variant="error" as="p">
            {error}
          </Text>
        )}

        {canDecide && (
          <div className="mt-auto flex gap-2 border-t border-border/30 pt-2">
            {denying ? (
              <>
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => void send("deny")}
                  disabled={acting || !reason.trim()}
                  className="text-status-error"
                >
                  {acting ? (
                    <Loader2 className="h-3 w-3 animate-spin" />
                  ) : (
                    <X className="h-3 w-3" />
                  )}
                  Deny
                </Button>
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => setDenying(false)}
                >
                  Cancel
                </Button>
              </>
            ) : (
              <>
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => void send("approve")}
                  disabled={acting}
                  className="text-primary"
                >
                  {acting ? (
                    <Loader2 className="h-3 w-3 animate-spin" />
                  ) : (
                    <Check className="h-3 w-3" />
                  )}
                  Approve
                </Button>
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => {
                    setDenying(true);
                    setReason("");
                    setError(null);
                  }}
                >
                  <X className="h-3 w-3" />
                  Deny
                </Button>
              </>
            )}
          </div>
        )}
      </CardContent>
    </Card>
  );
}
