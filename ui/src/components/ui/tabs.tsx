import { cn } from "@/lib/cn";
import { useRef, type KeyboardEvent } from "react";

interface Tab {
  id: string;
  label: string;
  /** The count of what the tab shows, in a badge after its label. */
  count?: number;
}

interface TabsProps {
  tabs: Tab[];
  active: string;
  onChange: (id: string) => void;
}

/**
 * Tabs selects one view of a page. The active tab has a bar under it. The
 * arrow keys, Home and End move to a tab and select it.
 */
export function Tabs({ tabs, active, onChange }: TabsProps) {
  const refs = useRef<(HTMLButtonElement | null)[]>([]);

  const onKeyDown = (e: KeyboardEvent, i: number) => {
    const last = tabs.length - 1;
    const next =
      e.key === "ArrowRight"
        ? i === last
          ? 0
          : i + 1
        : e.key === "ArrowLeft"
          ? i === 0
            ? last
            : i - 1
          : e.key === "Home"
            ? 0
            : e.key === "End"
              ? last
              : -1;
    if (next < 0) return;
    e.preventDefault();
    refs.current[next]?.focus();
    onChange(tabs[next].id);
  };

  return (
    <div role="tablist" className="mb-4 flex gap-6 border-b border-border">
      {tabs.map((t, i) => {
        const selected = t.id === active;
        return (
          <button
            key={t.id}
            ref={(el) => {
              refs.current[i] = el;
            }}
            type="button"
            role="tab"
            aria-selected={selected}
            tabIndex={selected ? 0 : -1}
            onClick={() => onChange(t.id)}
            onKeyDown={(e) => onKeyDown(e, i)}
            className={cn(
              "-mb-px flex items-center gap-2 border-b-2 px-1 pb-2 text-body font-medium transition-colors focus-visible:outline-2 focus-visible:outline-accent-light",
              selected
                ? "border-accent-light text-text"
                : "border-transparent text-text-muted hover:border-white/20 hover:text-text",
            )}
          >
            {t.label}
            {t.count !== undefined && (
              <span className="rounded-full bg-white/10 px-2 text-small text-text">
                {t.count}
              </span>
            )}
          </button>
        );
      })}
    </div>
  );
}
