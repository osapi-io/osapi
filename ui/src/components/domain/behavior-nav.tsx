import { Link } from "react-router-dom";
import { ArrowRight } from "lucide-react";
import { TextLink } from "@/components/ui/text-link";
import { usePlan } from "@/hooks/use-plan";

/** The breadcrumb of a behavior, as DetailPage has: Behaviors →, its area. */
export function BackLink({ area }: { area?: string }) {
  return (
    <nav
      aria-label="Breadcrumb"
      className="mb-4 flex items-center gap-1 text-sm text-text-muted"
    >
      <TextLink to="/behaviors">Behaviors</TextLink>
      {area && <span className="text-text-muted/60">{area}</span>}
    </nav>
  );
}

/** The way to the plan, with its count of steps, once it has one. */
export function PlanLink() {
  const { steps } = usePlan();
  if (steps.length === 0) return null;
  return (
    <Link
      to="/plans"
      className="inline-flex h-8 items-center gap-2 rounded-md border border-border px-3 text-xs font-semibold text-text transition-colors hover:border-white/20"
    >
      Open the plan: {steps.length} {steps.length === 1 ? "step" : "steps"}
      <ArrowRight aria-hidden className="h-3.5 w-3.5" />
    </Link>
  );
}
