import { cn } from "@/lib/cn";
import { AlertCircle, RotateCw } from "lucide-react";
import { Button } from "@/components/ui/button";

interface ErrorBannerProps {
  message: string;
  size?: "sm" | "md";
  /** Calls again, such as the refresh of usePolling: a Retry button. */
  onRetry?: () => void;
  className?: string;
}

/**
 * ErrorBanner says what failed. A page shows it above what it last had,
 * and a screen reader reads it when it shows.
 */
export function ErrorBanner({
  message,
  size = "md",
  onRetry,
  className,
}: ErrorBannerProps) {
  return (
    <div
      role="alert"
      className={cn(
        "flex items-center gap-2 rounded-md border border-status-error/20 bg-status-error/5",
        size === "sm" ? "items-start px-3 py-2" : "p-4",
        className,
      )}
    >
      <AlertCircle
        className={cn(
          "shrink-0 text-status-error",
          size === "sm" ? "mt-0.5 h-4 w-4" : "h-5 w-5",
        )}
      />
      <p className="text-body text-status-error">{message}</p>
      {onRetry && (
        <Button
          variant="secondary"
          size="sm"
          className="ml-auto shrink-0"
          onClick={onRetry}
        >
          <RotateCw className="h-3.5 w-3.5" />
          Retry
        </Button>
      )}
    </div>
  );
}
