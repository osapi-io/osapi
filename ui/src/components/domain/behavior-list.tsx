import { Link } from "react-router-dom";
import type { Permission } from "@/lib/permissions";
import { ListBox } from "@/components/ui/list-box";
import { ArrowRight, CornerDownRight, Lock } from "lucide-react";
import { SectionLabel } from "@/components/ui/section-label";
import { Text } from "@/components/ui/text";
import { KindMark } from "@/components/domain/method-kind";
import { runName } from "@/lib/catalog-index";
import type { CatalogBehavior } from "@/lib/catalog";
import { SourceTag } from "@/components/domain/source-tag";

interface BehaviorListProps {
  /** The heading of the list, such as an area's label. */
  label: string;
  /** A line under the heading. */
  note?: string;
  behaviors: CatalogBehavior[];
  /** Whether the viewer's role may run a method that needs the permission. */
  allowed: (permission: Permission | undefined) => boolean;
}

/**
 * BehaviorList is the behaviors of one area, each a row that opens its page,
 * with → at its end: its title and name, what it manages, a mark for each method (read, write
 * or action, faint when the viewer's role cannot run it), and the behaviors
 * that it calls. A behavior under a parent, such as the SSH keys of a user,
 * is under its parent's row.
 */
export function BehaviorList({
  label,
  note,
  behaviors,
  allowed,
}: BehaviorListProps) {
  return (
    <section>
      <div className="flex items-baseline gap-3">
        <SectionLabel>{label}</SectionLabel>
        <Text variant="muted" className="mb-2">
          {behaviors.length} {behaviors.length === 1 ? "behavior" : "behaviors"}
        </Text>
      </div>
      {note && (
        <Text variant="muted" as="p" className="-mt-1 mb-2">
          {note}
        </Text>
      )}
      <ListBox divided>
        {behaviors.map((b) => (
          <BehaviorRow key={b.name} behavior={b} allowed={allowed} />
        ))}
      </ListBox>
    </section>
  );
}

function BehaviorRow({
  behavior: b,
  allowed,
}: {
  behavior: CatalogBehavior;
  allowed: (permission: Permission | undefined) => boolean;
}) {
  const locked = b.methods.map((m) => !b.internal && !allowed(m.permission));
  const none = !b.internal && locked.every(Boolean);
  // An extension with no title has its name as its title: show it one time.
  const named = b.title === b.name;
  return (
    <li>
      <Link
        to={`/behaviors/${b.name}`}
        className="group grid grid-cols-[minmax(0,17rem)_minmax(0,1fr)_auto] items-center gap-x-6 gap-y-1 px-4 py-3 transition-colors hover:bg-white/[0.03] focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-accent-light max-md:grid-cols-[minmax(0,1fr)_auto]"
      >
        <div className="flex min-w-0 items-center gap-2">
          {b.parent && (
            <CornerDownRight className="h-3.5 w-3.5 shrink-0 text-text-muted/60" />
          )}
          <span
            className={`${named ? "shrink-0" : "truncate"} text-sm font-semibold text-white`}
          >
            {b.title}
          </span>
          {/* The name keeps its width; the title and the tag of an
              extension shrink, so the tag stays in the cell. */}
          {!named && (
            <span className="shrink-0 font-mono text-xs text-text-muted">
              {b.name}
            </span>
          )}
          <SourceTag source={b.source} />
        </div>
        <Text
          variant="muted"
          size="body"
          truncate
          className="max-md:col-span-2 max-md:row-start-2"
        >
          {b.doc}
        </Text>
        <div className="flex items-center gap-3">
          {b.uses.length > 0 && (
            <span
              className="hidden font-mono text-xs text-text-muted lg:inline"
              title={`Calls ${b.uses.join(", ")}`}
            >
              calls {b.uses.join(", ")}
            </span>
          )}
          <span className="flex items-center gap-0.5">
            {b.methods.map((m, i) => (
              <KindMark
                key={m.name}
                kind={m.kind}
                locked={locked[i]}
                title={`${runName(b.name, m.name)}: ${m.kind}${locked[i] ? `, needs ${m.permission ?? "a permission that is not known"}` : ""}`}
              />
            ))}
          </span>
          {none && (
            <Lock
              className="h-3.5 w-3.5 text-text-muted/60"
              aria-label="Your role can run none of its methods"
            />
          )}
          <ArrowRight
            aria-hidden
            className="h-4 w-4 text-text-muted/40 transition-colors group-hover:text-text-muted"
          />
        </div>
      </Link>
    </li>
  );
}
