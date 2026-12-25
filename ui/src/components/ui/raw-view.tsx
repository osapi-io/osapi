import { useState } from "react";
import { Check, Copy } from "lucide-react";
import { Button } from "@/components/ui/button";

interface RawViewProps {
  /** The body that the API returned, as the page has it. */
  value: unknown;
}

/**
 * RawView is the JSON of a resource as the API returned it, read-only, with
 * a button that copies it.
 */
export function RawView({ value }: RawViewProps) {
  const json = JSON.stringify(value, null, 2) ?? "";
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    await navigator.clipboard.writeText(json);
    setCopied(true);
    setTimeout(() => setCopied(false), 1500);
  };

  return (
    <div className="relative">
      <Button
        variant="ghost"
        size="sm"
        className="absolute right-2 top-2"
        onClick={() => void copy()}
      >
        {copied ? (
          <Check className="h-3.5 w-3.5" />
        ) : (
          <Copy className="h-3.5 w-3.5" />
        )}
        {copied ? "Copied" : "Copy"}
      </Button>
      <pre className="max-h-[70vh] overflow-auto rounded-md border border-border bg-surface p-4 pr-24 font-mono text-code text-text">
        {json}
      </pre>
    </div>
  );
}
