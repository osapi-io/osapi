import {
  useCallback,
  useEffect,
  useId,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { Ellipsis } from "lucide-react";
import { cn } from "@/lib/cn";
import { ConfirmModal } from "@/components/ui/confirm-modal";
import { IconButton } from "@/components/ui/icon-button";
import { useOutsideClick } from "@/hooks/use-outside-click";
import { usePopoverKeyboard } from "@/hooks/use-popover-keyboard";

interface ActionMenuItem {
  label: string;
  onSelect: () => void | Promise<void>;
  /** A change that cannot be undone, such as a delete: red. */
  danger?: boolean;
  /** Why the item is off for this user or this resource; it is off when set. */
  disabledReason?: string;
  /** A question before the change, in a ConfirmModal. */
  confirm?: { title: string; message: ReactNode; confirmLabel: string };
}

interface ActionMenuProps {
  /** What the menu acts on, such as "Actions for web-01". */
  label: string;
  items: ActionMenuItem[];
}

/**
 * ActionMenu is the actions of a resource behind a "more" button. The arrow
 * keys move in it, Enter selects and Esc closes it. An item with confirm asks
 * first: it is the one confirm pattern for each action that changes state.
 */
export function ActionMenu({ label, items }: ActionMenuProps) {
  const [open, setOpen] = useState(false);
  const [at, setAt] = useState({ top: 0, right: 0 });
  const [asking, setAsking] = useState<ActionMenuItem | null>(null);
  const [busy, setBusy] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const menuId = useId();

  const close = useCallback(() => setOpen(false), []);
  useOutsideClick(root, close, open);

  // The menu is fixed to the window, so a table that scrolls does not cut
  // it. It closes when the page scrolls or the window changes size.
  const show = useCallback(() => {
    const r = button.current?.getBoundingClientRect();
    if (r) setAt({ top: r.bottom + 4, right: window.innerWidth - r.right });
    setOpen(true);
  }, []);
  useEffect(() => {
    if (!open) return;
    window.addEventListener("scroll", close, true);
    window.addEventListener("resize", close);
    return () => {
      window.removeEventListener("scroll", close, true);
      window.removeEventListener("resize", close);
    };
  }, [open, close]);

  const choose = (item: ActionMenuItem) => {
    if (item.disabledReason) return;
    setOpen(false);
    if (item.confirm) setAsking(item);
    else void item.onSelect();
  };

  const confirmed = async () => {
    if (!asking) return;
    setBusy(true);
    try {
      await asking.onSelect();
    } finally {
      setBusy(false);
      setAsking(null);
    }
  };

  const { activeIndex, setActiveIndex, handleKeyDown } = usePopoverKeyboard({
    itemCount: items.length,
    onSelect: (i) => choose(items[i]),
    onClose: close,
    onOpen: show,
    open,
    listRef: list,
  });

  return (
    // A click or a key in the menu does not reach a row under it. Tab
    // leaves the menu, so it closes.
    <div
      ref={root}
      className="relative inline-flex"
      onClick={(e) => e.stopPropagation()}
      onKeyDown={(e) => {
        e.stopPropagation();
        if (e.key === "Tab") close();
      }}
    >
      <IconButton
        ref={button}
        icon={Ellipsis}
        label={label}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls={open ? menuId : undefined}
        aria-activedescendant={
          open && activeIndex >= 0 ? `${menuId}-${activeIndex}` : undefined
        }
        onClick={() => (open ? close() : show())}
        onKeyDown={handleKeyDown}
      />
      {open && (
        <div
          ref={list}
          id={menuId}
          role="menu"
          aria-label={label}
          style={{ top: at.top, right: at.right }}
          className="fixed z-50 min-w-44 rounded-md border border-border/60 bg-card py-1 shadow-xl"
        >
          {items.map((item, i) => (
            <button
              key={item.label}
              id={`${menuId}-${i}`}
              type="button"
              role="menuitem"
              tabIndex={-1}
              aria-disabled={item.disabledReason ? true : undefined}
              title={item.disabledReason}
              onMouseEnter={() => setActiveIndex(i)}
              onClick={() => choose(item)}
              className={cn(
                "flex w-full items-center px-4 py-2 text-left text-body transition-colors",
                item.danger ? "text-status-error" : "text-text",
                i === activeIndex && "bg-white/10",
                item.disabledReason
                  ? "cursor-not-allowed opacity-50"
                  : "hover:bg-white/10",
              )}
            >
              {item.label}
            </button>
          ))}
        </div>
      )}
      {asking?.confirm && (
        <ConfirmModal
          open
          title={asking.confirm.title}
          action={asking.confirm.confirmLabel}
          danger={asking.danger ?? false}
          busy={busy}
          onConfirm={() => void confirmed()}
          onClose={() => setAsking(null)}
        >
          {asking.confirm.message}
        </ConfirmModal>
      )}
    </div>
  );
}
