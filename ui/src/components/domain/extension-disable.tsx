import { useState } from "react";
import { Loader2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { ErrorBanner } from "@/components/ui/error-banner";
import { Input } from "@/components/ui/input";
import { Modal } from "@/components/ui/modal";
import { Text } from "@/components/ui/text";
import { disableExtension } from "@/sdk/gen/extension-api-extension/extension-api-extension";

/** What a disable takes off: one version of an extension, or each one. */
export interface DisableTarget {
  name: string;
  /** The module version; without one, each version. */
  version?: string;
}

interface ExtensionDisableProps {
  target: DisableTarget | null;
  onClose: () => void;
  /** After the controller put the entry on the deny list. */
  onDisabled: () => void;
}

/**
 * ExtensionDisable asks for the reason of a disable, as osapi client
 * extension disable --reason takes it, and puts the entry on the deny list
 * of the fleet. A refusal of the controller stays in the dialog.
 */
export function ExtensionDisable({
  target,
  onClose,
  onDisabled,
}: ExtensionDisableProps) {
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const close = () => {
    setReason("");
    setError(null);
    onClose();
  };
  const send = async () => {
    if (!target) return;
    setBusy(true);
    setError(null);
    try {
      const res = await disableExtension(target.name, {
        ...(target.version ? { version: target.version } : {}),
        reason: reason.trim(),
      });
      if (res.status >= 300) {
        setError(
          (res.data as { error?: string } | undefined)?.error ??
            "Failed to disable the extension",
        );
        return;
      }
      setReason("");
      onDisabled();
    } catch (e) {
      setError(
        e instanceof Error ? e.message : "Failed to disable the extension",
      );
    } finally {
      setBusy(false);
    }
  };

  const what = target?.version
    ? `${target.name} ${target.version}`
    : `each version of ${target?.name}`;
  return (
    <Modal open={!!target} onClose={close} title={`Disable ${what}`}>
      <div className="space-y-4">
        <Text variant="muted" as="p">
          osapi stops calling {what} on each host: its routes, its jobs, its
          reconcilers and its facts. The code stays in each binary. Enable turns
          it on again.
        </Text>
        <Input
          id="extension-disable-reason"
          label="Reason"
          value={reason}
          maxLength={1024}
          placeholder="it deletes the wrong backups"
          onChange={(e) => setReason(e.target.value)}
        />
        {error && <ErrorBanner message={error} />}
        <div className="flex justify-end gap-2">
          <Button variant="ghost" size="sm" onClick={close}>
            Cancel
          </Button>
          <Button
            variant="destructive"
            size="sm"
            onClick={() => void send()}
            disabled={busy || reason.trim() === ""}
          >
            {busy && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
            Disable
          </Button>
        </div>
      </div>
    </Modal>
  );
}
