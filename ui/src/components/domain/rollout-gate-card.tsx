import { useState } from "react";
import { Check, Loader2, X } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Text } from "@/components/ui/text";
import { Time } from "@/components/ui/time";
import { useStatus } from "@/hooks/use-status";
import type { ClusterGateStatus } from "@/sdk/gen/schemas";
import {
  approveClusterGate,
  denyClusterGate,
} from "@/sdk/gen/cluster-api-cluster/cluster-api-cluster";

interface RolloutGateCardProps {
  gate: ClusterGateStatus;
  /** The number of the batch that the gate opens. */
  batch: number;
  canApprove: boolean;
  canDeny: boolean;
  onRefresh?: () => void;
}

/**
 * RolloutGateCard is the gate of the rollout that waits for an admin: its
 * batch and since when it waits. An admin approves it, and the batch starts,
 * or denies it with a reason, and the rollout stops, as the card of an
 * extension that waits for its approval has them.
 */
export function RolloutGateCard({
  gate,
  batch,
  canApprove,
  canDeny,
  onRefresh,
}: RolloutGateCardProps) {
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
          ? await approveClusterGate(gate.id)
          : await denyClusterGate(gate.id, { reason: reason.trim() });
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

  return (
    <Card className="flex flex-col">
      <CardHeader>
        <CardTitle>
          Batch {batch} waits for an {gate.kind}
        </CardTitle>
        <Badge variant={statusColor.variant(gate.state)} className="ml-auto">
          {gate.state}
        </Badge>
      </CardHeader>
      <CardContent className="flex flex-1 flex-col gap-2">
        <Text variant="muted" as="p">
          Gate {gate.id}
          {gate.at && (
            <>
              {" "}
              · waits since <Time value={gate.at} />
            </>
          )}
        </Text>
        <Text variant="muted" as="p">
          Approve starts the batch. Deny stops the rollout, and Resume puts the
          gate back to pending.
        </Text>
        {denying && (
          <Input
            autoFocus
            aria-label="Reason"
            placeholder="Reason, which the rollout shows"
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
        {(canApprove || canDeny) && (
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
                {canApprove && (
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
                )}
                {canDeny && (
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
                )}
              </>
            )}
          </div>
        )}
      </CardContent>
    </Card>
  );
}
