import { cn } from "@/lib/cn";
import type { ElementType, HTMLAttributes } from "react";

type TextVariant =
  | "default"
  | "muted"
  | "label"
  | "mono"
  | "mono-muted"
  | "mono-primary"
  | "error"
  | "warn"
  | "primary"
  | "accent";

// The body size and the small size of the type scale in index.css.
type TextSize = "body" | "small";

interface TextProps extends HTMLAttributes<HTMLElement> {
  variant?: TextVariant;
  size?: TextSize;
  as?: ElementType;
  truncate?: boolean;
}

const variantClasses: Record<TextVariant, string> = {
  default: "text-text",
  muted: "text-text-muted",
  label: "font-medium text-text-muted",
  mono: "font-mono text-text",
  "mono-muted": "font-mono text-text-muted",
  "mono-primary": "font-mono text-primary",
  error: "text-status-error",
  warn: "text-status-pending",
  primary: "text-primary",
  accent: "text-accent-light",
};

const sizeClasses: Record<TextSize, string> = {
  body: "text-body",
  small: "text-small",
};

export function Text({
  variant = "default",
  size = "body",
  as: Component = "span",
  truncate,
  className,
  ...props
}: TextProps) {
  return (
    <Component
      className={cn(
        sizeClasses[size],
        variantClasses[variant],
        truncate && "truncate",
        className,
      )}
      {...props}
    />
  );
}
