import { cn } from "@/lib/cn";
import type { ReactNode } from "react";

type HealthDotColor = "ok" | "warn" | "error" | "muted";

interface HealthDotProps {
  status: boolean | HealthDotColor;
  /**
   * The words of the status, beside the dot, so the color is not the only
   * sign. Leave it out only where words of the status are beside the dot.
   */
  label?: ReactNode;
  className?: string;
}

const colorMap: Record<HealthDotColor, string> = {
  ok: "bg-primary",
  warn: "bg-status-pending",
  error: "bg-status-error",
  muted: "bg-text-muted",
};

export function HealthDot({ status, label, className }: HealthDotProps) {
  const color =
    typeof status === "boolean"
      ? status
        ? colorMap.ok
        : colorMap.error
      : colorMap[status];

  const dot = (
    <span
      aria-hidden
      className={cn(
        "inline-block h-2 w-2 shrink-0 rounded-full",
        color,
        label === undefined && className,
      )}
    />
  );
  if (label === undefined) return dot;

  return (
    <span className={cn("inline-flex items-center gap-1.5", className)}>
      {dot}
      <span>{label}</span>
    </span>
  );
}
