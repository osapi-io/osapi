import { cn } from "@/lib/cn";
import type { ButtonHTMLAttributes, ElementType, Ref } from "react";

type IconButtonVariant = "ghost" | "danger" | "accent";

interface IconButtonProps extends Omit<
  ButtonHTMLAttributes<HTMLButtonElement>,
  "title" | "aria-label"
> {
  icon: ElementType;
  /** What the button does: its name for a screen reader, and its tooltip. */
  label: string;
  ref?: Ref<HTMLButtonElement>;
  variant?: IconButtonVariant;
  size?: "sm" | "md";
}

const variantClasses: Record<IconButtonVariant, string> = {
  ghost: "text-text-muted hover:bg-white/5 hover:text-text",
  danger: "text-text-muted hover:text-status-error",
  accent: "text-text-muted hover:text-primary",
};

const sizeClasses: Record<"sm" | "md", string> = {
  sm: "rounded p-1",
  md: "rounded-md p-1.5",
};

/**
 * IconButton is a button that shows only an icon. Its label names it for a
 * screen reader and shows as a tooltip, as it has no words. A disabled one
 * is at half opacity, with no pointer.
 */
export function IconButton({
  icon: Icon,
  label,
  variant = "ghost",
  size = "sm",
  className,
  ...props
}: IconButtonProps) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      className={cn(
        "transition-colors focus-visible:outline-2 focus-visible:outline-accent-light disabled:cursor-not-allowed disabled:opacity-50",
        sizeClasses[size],
        variantClasses[variant],
        className,
      )}
      {...props}
    >
      <Icon aria-hidden className="h-4 w-4" />
    </button>
  );
}
