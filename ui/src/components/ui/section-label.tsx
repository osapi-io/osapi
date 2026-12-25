import { cn } from "@/lib/cn";
import type { ElementType, ReactNode } from "react";

interface SectionLabelProps {
  children: ReactNode;
  icon?: ElementType;
  className?: string;
}

/**
 * SectionLabel is the heading of a part of a page, in the ink color: color
 * is for status only.
 */
export function SectionLabel({
  children,
  icon: Icon,
  className,
}: SectionLabelProps) {
  return (
    <h2
      className={cn(
        "mb-2 flex items-center gap-2 text-section text-text",
        className,
      )}
    >
      {Icon && <Icon aria-hidden className="h-4 w-4 text-text-muted" />}
      {children}
    </h2>
  );
}
