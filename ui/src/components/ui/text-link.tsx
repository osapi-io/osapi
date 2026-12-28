import { useState, type ReactNode } from "react";
import { Link } from "react-router-dom";
import { ArrowRight, ArrowUpRight, Check, Copy } from "lucide-react";
import { cn } from "@/lib/cn";

const linkClass =
  "inline-flex items-center gap-1 rounded-sm text-heading-1 underline-offset-[0.2em] hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent-light";

interface TextLinkProps {
  /** A page of the app: the link has → after it. */
  to?: string;
  /**
   * An address that leaves the app. An http or https URL opens in a new tab,
   * with ↗ after it. Another scheme, such as tls:// or grpcs://, is not an
   * address that a browser opens: it shows as text with a copy button.
   */
  href?: string;
  children?: ReactNode;
  /** In a table row that has its own → at its end, the name leaves out its →. */
  arrow?: boolean;
  className?: string;
}

/**
 * TextLink is the one link of the app: a page of the app in the link color
 * with →, an address outside it with ↗ in a new tab, and an address that a
 * browser cannot open as monospace text with a copy button.
 */
export function TextLink({
  to,
  href,
  children,
  arrow = true,
  className,
}: TextLinkProps) {
  if (to !== undefined) {
    return (
      <Link to={to} className={cn(linkClass, className)}>
        {children}
        {arrow && <ArrowRight aria-hidden className="h-3.5 w-3.5 shrink-0" />}
      </Link>
    );
  }
  const url = href ?? "";
  if (!/^https?:\/\//i.test(url)) {
    return <CopyText value={url} className={className} />;
  }
  const words = typeof children === "string" ? children : url;
  return (
    <a
      href={url}
      target="_blank"
      rel="noopener noreferrer"
      aria-label={`${words} (opens in a new tab)`}
      className={cn(
        linkClass,
        "min-w-0 font-mono text-code wrap-anywhere",
        className,
      )}
    >
      {children ?? url}
      <ArrowUpRight aria-hidden className="h-3.5 w-3.5 shrink-0" />
    </a>
  );
}

/** CopyText is a value in monospace with a button that copies it. */
export function CopyText({
  value,
  className,
}: {
  value: string;
  className?: string;
}) {
  const [copied, setCopied] = useState(false);
  return (
    <span className={cn("inline-flex min-w-0 items-center gap-1", className)}>
      <span
        className="min-w-0 font-mono text-code text-text wrap-anywhere"
        title={value}
      >
        {value}
      </span>
      <button
        type="button"
        aria-label={`Copy ${value}`}
        title="Copy"
        onClick={() => {
          void navigator.clipboard?.writeText(value);
          setCopied(true);
          setTimeout(() => setCopied(false), 1500);
        }}
        className="shrink-0 rounded-sm p-0.5 text-text-muted transition-colors hover:text-text focus-visible:outline-2 focus-visible:outline-accent-light"
      >
        {copied ? (
          <Check aria-hidden className="h-3.5 w-3.5 text-primary" />
        ) : (
          <Copy aria-hidden className="h-3.5 w-3.5" />
        )}
      </button>
    </span>
  );
}
