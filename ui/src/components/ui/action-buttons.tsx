import { useState, type ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { ConfirmModal } from "@/components/ui/confirm-modal";

export interface Action {
  label: string;
  /** The action that a person most likely wants: a filled button. */
  primary?: boolean;
  /** A change that cannot be undone, such as a delete: red. */
  danger?: boolean;
  onSelect: () => Promise<unknown> | void;
  /** A question before the change, in a ConfirmModal. */
  confirm?: { title: string; message: ReactNode; confirmLabel: string };
}

/**
 * ActionButtons is the actions of the page of one thing, as labeled
 * buttons. An action with confirm asks first.
 */
export function ActionButtons({ actions }: { actions: Action[] }) {
  const [asking, setAsking] = useState<Action | null>(null);
  const [busy, setBusy] = useState(false);
  const send = async (action: Action) => {
    setBusy(true);
    await action.onSelect();
    setBusy(false);
    setAsking(null);
  };

  return (
    <>
      {actions.map((action) => (
        <Button
          key={action.label}
          variant={action.primary ? "primary" : "ghost"}
          size="sm"
          className={
            action.primary
              ? undefined
              : action.danger
                ? "border border-status-error/60 text-status-error hover:text-status-error"
                : "border border-border"
          }
          onClick={() =>
            action.confirm ? setAsking(action) : void send(action)
          }
        >
          {action.label}
        </Button>
      ))}
      {asking?.confirm && (
        <ConfirmModal
          open
          title={asking.confirm.title}
          action={asking.confirm.confirmLabel}
          danger={asking.danger ?? false}
          busy={busy}
          onConfirm={() => void send(asking)}
          onClose={() => setAsking(null)}
        >
          {asking.confirm.message}
        </ConfirmModal>
      )}
    </>
  );
}
