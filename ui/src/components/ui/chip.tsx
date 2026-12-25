import { cn } from "@/lib/cn";
import type { ReactNode } from "react";

interface ChipProps {
  children: ReactNode;
  /** How many items the chip stands for, after its words. */
  count?: number;
  /** Whether the filter is on. */
  active?: boolean;
  /** Makes the chip a filter: a filled button that you can click. */
  onClick?: () => void;
  className?: string;
}

/**
 * Chip is a short value, such as a label of an agent. A static chip has an
 * outline. A chip with onClick is a filter: it is filled, and aria-pressed
 * tells whether it is on.
 */
export function Chip({
  children,
  count,
  active = false,
  onClick,
  className,
}: ChipProps) {
  const content = (
    <>
      {children}
      {count !== undefined && <span className="opacity-70">{count}</span>}
    </>
  );

  if (!onClick) {
    return (
      <span
        className={cn(
          "inline-flex items-center gap-1 rounded-full border border-border px-2 py-0.5 text-small text-text-muted",
          className,
        )}
      >
        {content}
      </span>
    );
  }

  return (
    <button
      type="button"
      aria-pressed={active}
      onClick={onClick}
      className={cn(
        "inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-small font-medium transition-colors focus-visible:outline-2 focus-visible:outline-accent-light",
        active
          ? "bg-accent-light text-white hover:bg-accent-light/80"
          : "bg-white/10 text-text hover:bg-white/20",
        className,
      )}
    >
      {content}
    </button>
  );
}
