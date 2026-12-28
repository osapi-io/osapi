import { Badge } from "@/components/ui/badge";

/**
 * SourceTag tags a part of an extension with where it comes from, as the API
 * gives it: its vendor and its module@version, such as acme
 * github.com/acme/osapi-backup@v0.4.0. A built-in has no source, and no tag.
 */
export function SourceTag({ source }: { source?: string }) {
  if (!source) return null;
  const [vendor, module] = source.split(" ");
  return (
    <Badge title={`From the extension ${source}`} className="shrink-0">
      {vendor}
      {module && <span className="font-mono font-normal">{module}</span>}
    </Badge>
  );
}
