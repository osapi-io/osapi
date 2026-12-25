import { useState } from "react";
import { ActionMenu } from "@/components/ui/action-menu";
import { AdmissionState } from "@/sdk/gen/schemas";
import { Card, CardHeader, CardTitle, CardContent } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { CopyField } from "@/components/ui/copy-field";
import { Input } from "@/components/ui/input";
import { Text } from "@/components/ui/text";
import { HealthDot } from "@/components/ui/health-dot";
import {
  Check,
  X,
  Loader2,
  ShieldAlert,
  ShieldCheck,
  ShieldOff,
} from "lucide-react";
import type { Admission } from "@/sdk/gen/schemas";
import {
  admitMachine,
  rejectMachine,
  revokeMachine,
  deleteMachine,
} from "@/sdk/gen/admission-api-admission/admission-api-admission";
import { useStatus } from "@/hooks/use-status";
import { formatAgeSince, shortFingerprint } from "@/lib/format";

interface AdmissionCardProps {
  record: Admission;
  /** The viewer has admission:write. */
  canWrite: boolean;
  onRefresh?: () => void;
}

// Which form is open: admit asks for the fingerprint that the host prints,
// reject for a reason. Revoke and Delete are in the menu of the row.
type Form = "admit" | "reject" | null;

const icons = {
  pending: ShieldAlert,
  admitted: ShieldCheck,
} as const;

export function AdmissionCard({
  record,
  canWrite,
  onRefresh,
}: AdmissionCardProps) {
  const [form, setForm] = useState<Form>(null);
  const statusColor = useStatus();
  const [value, setValue] = useState("");
  const [acting, setActing] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const Icon = icons[record.state as keyof typeof icons] ?? ShieldOff;

  const open = (f: Form) => {
    setForm(f);
    setValue("");
    setError(null);
  };

  const submit = async () => {
    setActing(true);
    setError(null);
    try {
      const resp =
        form === "admit"
          ? await admitMachine(record.machine_id, { fingerprint: value.trim() })
          : await rejectMachine(record.machine_id, { reason: value.trim() });
      if (resp.status === 204) {
        setForm(null);
        onRefresh?.();
      } else {
        setError((resp.data as { error?: string })?.error ?? `${form} failed`);
      }
    } catch {
      setError(`${form} failed`);
    }
    setActing(false);
  };

  return (
    <Card variant="active" className="flex flex-col">
      <CardHeader>
        <Icon className="h-4 w-4 text-accent-light" />
        <CardTitle className="truncate" title={record.hostname}>
          {record.hostname}
        </CardTitle>
        <div className="ml-auto flex items-center gap-2">
          {/* Online is said by "Last seen"; the dot shows only a machine
              that is not, so the card has one mark for each state. */}
          {!record.online && (
            <HealthDot
              status={record.online}
              label="offline"
              className="text-small text-text-muted"
            />
          )}
          <Badge variant={statusColor.variant(record.state)}>
            {record.state}
          </Badge>
        </div>
      </CardHeader>
      <CardContent className="flex flex-1 flex-col gap-1.5">
        <div className="space-y-0.5">
          <CopyField label="Machine ID" value={record.machine_id} />
          <CopyField
            label="Fingerprint"
            value={record.fingerprint}
            display={shortFingerprint(record.fingerprint)}
          />
          {record.encryption_key && (
            <CopyField
              label="Encryption key"
              value={record.encryption_key}
              display={shortFingerprint(record.encryption_key)}
            />
          )}
        </div>
        <Text variant="muted" as="p">
          Last seen {formatAgeSince(record.last_seen) || "never"}
          {record.requested_at &&
            ` · requested ${formatAgeSince(record.requested_at)}`}
        </Text>
        {record.reason && (
          <Text variant="muted" as="p">
            Reason: {record.reason}
          </Text>
        )}
        {record.previous && (
          <Text variant="warn" as="p">
            Asks again after it was {record.previous}
            {record.previous_fingerprint &&
              record.previous_fingerprint !== record.fingerprint &&
              ", with a different key"}
            .
          </Text>
        )}

        {form && (
          <Input
            autoFocus
            placeholder={
              form === "admit"
                ? "Fingerprint from osapi pki key get --name agent"
                : "Reason (optional)"
            }
            value={value}
            onChange={(e) => setValue(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") void submit();
              if (e.key === "Escape") setForm(null);
            }}
          />
        )}
        {error && (
          <Text variant="error" as="p">
            {error}
          </Text>
        )}

        {canWrite && (form || record.state === AdmissionState.pending) && (
          <div className="mt-auto flex gap-2 border-t border-border/30 pt-2">
            {form ? (
              <>
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={submit}
                  disabled={acting || (form === "admit" && !value.trim())}
                  className={
                    form === "admit" ? "text-primary" : "text-status-error"
                  }
                >
                  {acting ? (
                    <Loader2 className="h-3 w-3 animate-spin" />
                  ) : (
                    <Check className="h-3 w-3" />
                  )}
                  {form === "admit" ? "Admit" : "Reject"}
                </Button>
                <Button variant="ghost" size="sm" onClick={() => setForm(null)}>
                  Cancel
                </Button>
              </>
            ) : record.state === AdmissionState.pending ? (
              <>
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => open("admit")}
                  className="text-primary"
                >
                  <Check className="h-3 w-3" />
                  Admit
                </Button>
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => open("reject")}
                >
                  <X className="h-3 w-3" />
                  Reject
                </Button>
              </>
            ) : null}
          </div>
        )}
      </CardContent>
    </Card>
  );
}

/**
 * AdmissionActions is the menu of a record that is not pending: Revoke for
 * an admitted host, and Delete. Each asks first, in red. It throws the
 * refusal of the API, which the page shows.
 */
export function AdmissionActions({
  record,
  onDone,
}: {
  record: Admission;
  /** The refusal, or null, and the action: Revoke or Delete. */
  onDone: (error: string | null, what: string) => void;
}) {
  if (record.state === AdmissionState.pending) return null;
  const send = async (
    call: () => Promise<{ status: number; data: unknown }>,
    what: string,
  ) => {
    try {
      const resp = await call();
      onDone(
        resp.status === 204
          ? null
          : ((resp.data as { error?: string })?.error ?? `${what} failed`),
        what,
      );
    } catch {
      onDone(`${what} failed`, what);
    }
  };
  const host = record.hostname;
  return (
    <ActionMenu
      label={`Actions for ${host}`}
      items={[
        ...(record.state === AdmissionState.admitted
          ? [
              {
                label: "Revoke",
                danger: true,
                onSelect: () =>
                  send(() => revokeMachine(record.machine_id), "Revoke"),
                confirm: {
                  title: `Revoke ${host}`,
                  message: `Revoke the admission of ${host}? Revoke a host that is not trusted.`,
                  confirmLabel: "Revoke",
                },
              },
            ]
          : []),
        {
          label: "Delete",
          danger: true,
          onSelect: () =>
            send(() => deleteMachine(record.machine_id), "Delete"),
          confirm: {
            title: `Delete ${host}`,
            message: `Remove the key of ${host} and each record of it? A host that asks again is new. Use it for a host that goes away on purpose, such as a VM that is rebuilt.`,
            confirmLabel: "Delete",
          },
        },
      ]}
    />
  );
}
