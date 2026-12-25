import { useCallback, useMemo, useRef, useState } from "react";
import { usePlanCommands } from "@/hooks/use-plan-commands";
import { StepInputs } from "@/components/domain/step-inputs";
import { FileCode } from "lucide-react";
import { useVimNav } from "@/hooks/use-vim-nav";
import { useStepFocus } from "@/hooks/use-step-focus";
import { useAuth } from "@/hooks/use-auth";
import { useTargetAgents } from "@/hooks/use-agents";
import { useCatalog } from "@/hooks/use-catalog";
import { usePlan } from "@/hooks/use-plan";
import { ContentArea } from "@/components/layout/content-area";
import { Button } from "@/components/ui/button";
import { EmptyState } from "@/components/ui/empty-state";
import { PageHeader } from "@/components/ui/page-header";
import { StepCard } from "@/components/domain/step-card";
import { KindLegend } from "@/components/domain/method-kind";
import { SectionLabel } from "@/components/ui/section-label";
import { Text } from "@/components/ui/text";
import { TextLink } from "@/components/ui/text-link";
import { Checkbox } from "@/components/ui/checkbox";
import { StepPicker } from "@/components/domain/step-picker";
import { PlanPreflight } from "@/components/domain/plan-preflight";
import { PlanYAML } from "@/components/domain/plan-yaml";
import { ResultCard } from "@/components/domain/result-card";
import { RunLinks } from "@/components/domain/run-links";
import { JobChain } from "@/components/domain/job-chain";
import { RunBar } from "@/components/domain/run-bar";
import { deleteFileByName } from "@/sdk/gen/file-management-api-file-operations/file-management-api-file-operations";
import { runMethod } from "@/lib/run-method";
import { splitRefusal } from "@/lib/refusal";
import type { StepDef } from "@/lib/catalog-index";
import { permitted, type Permission } from "@/lib/permissions";
import {
  planYAML,
  preflight,
  runSummary,
  stepRunnable,
  stepStatus,
  type PlanStep,
} from "@/lib/plan";
import { traceIdOf } from "@/lib/trace";
import { followPending, hasPending, withPending } from "@/lib/outcome";
import { getJobByID } from "@/sdk/gen/job-management-api-job-operations/job-management-api-job-operations";
import type { JobDetailResponse } from "@/sdk/gen/schemas";

/** How often a pending host's job is read, and how many times: 15 minutes. */
const pendingPollMs = 3000;
const pendingPolls = 300;

/** fetchJob is the job, or none when the controller does not answer 200. */
async function fetchJob(id: string): Promise<JobDetailResponse | undefined> {
  const res = await getJobByID(id);
  return res.status === 200 ? (res.data as JobDetailResponse) : undefined;
}
import { runController } from "@/lib/run-controller";

/**
 * Plan is the composer: steps that run in order, each a method of a behavior
 * with its target and its input. A read starts on each agent; a write or an
 * action waits for a target. Run runs each step that can run, in order, and
 * keeps going after a step fails. A plan is not saved: it exports as YAML.
 */
export function Plan() {
  const { can, role } = useAuth();
  const { steps: defs, step: stepDef, hostFamilies, outcomes } = useCatalog();
  const {
    steps,
    addStep,
    removeStep,
    moveStep,
    setWith,
    setTarget,
    setOutcome,
    settleResult,
    resetSteps,
    clearSteps,
  } = usePlan();
  const [running, setRunning] = useState(false);
  const [yamlOpen, setYamlOpen] = useState(false);
  const [focusedId, setFocusedId] = useState<string | null>(null);
  // The signatures of the methods are for a developer, so they are hidden
  // at first.
  const [developer, setDeveloper] = useState(false);
  const stepRefs = useRef<Map<string, HTMLDivElement>>(new Map());
  const resultRefs = useRef<Map<string, HTMLDivElement>>(new Map());
  const focusStep = useStepFocus(stepRefs);

  const allowed = useCallback(
    (permission: Permission | undefined) => permitted(permission, can),
    [can],
  );
  const runnable = (s: PlanStep) => {
    const def = stepDef(s.run);
    return def !== undefined && stepRunnable(def, s);
  };
  const canRun = steps.some(runnable);
  const hasRun = steps.some(
    (s) => s.outcome === "done" || s.outcome === "error",
  );
  const summary = runSummary(steps, withPending(outcomes));

  // _any runs on one host that the controller picks, so no host is sure to
  // skip.
  const reached = useTargetAgents(
    [...new Set(steps.map((s) => s.target))].filter(
      (t) => t !== "" && t !== "_any",
    ),
  );
  const check = useMemo(
    () => preflight(steps, stepDef, (p) => allowed(p), reached, hostFamilies),
    [steps, stepDef, allowed, reached, hostFamilies],
  );

  const add = useCallback(
    (def: StepDef) => {
      const id = addStep(def);
      setFocusedId(id);
      focusStep(id);
    },
    [addStep, focusStep],
  );

  const scrollTo = useCallback(async (id: string) => {
    await new Promise((r) => setTimeout(r, 50));
    stepRefs.current
      .get(id)
      ?.scrollIntoView({ behavior: "smooth", block: "center" });
  }, []);

  const scrollToResult = useCallback(async (id: string) => {
    await new Promise((r) => setTimeout(r, 150));
    const el = resultRefs.current.get(id);
    if (!el) return;
    // The result sits a third of the way down, so the step above it shows.
    const y =
      el.getBoundingClientRect().top +
      window.scrollY -
      window.innerHeight * 0.3;
    window.scrollTo({ top: y, behavior: "smooth" });
  }, []);

  const handleRun = useCallback(async () => {
    setRunning(true);
    for (const step of steps) {
      const def = stepDef(step.run);
      if (!def || !stepRunnable(def, step)) continue;
      setFocusedId(step.id);
      await scrollTo(step.id);
      setOutcome(step.id, "running");
      try {
        const result = def.method
          ? await runMethod(def.method, step.target, step.with)
          : await runController(step);
        setOutcome(step.id, "done", result.data, undefined, traceIdOf(result));
        // A pending host waits for the confirm of the controller. The row
        // follows its job to the final state, and the run goes on.
        if (hasPending(result.data)) {
          void followPending(
            result.data,
            fetchJob,
            (from, to) => settleResult(step.id, from, to),
            () => new Promise((r) => setTimeout(r, pendingPollMs)),
            pendingPolls,
          );
        }
      } catch (err) {
        setOutcome(
          step.id,
          "error",
          undefined,
          err instanceof Error ? err.message : "Unknown error",
          (err as { traceId?: string } | undefined)?.traceId,
        );
      }
      await scrollToResult(step.id);
    }
    setFocusedId(null);
    setRunning(false);
  }, [steps, stepDef, setOutcome, settleResult, scrollTo, scrollToResult]);

  usePlanCommands({
    canRun,
    running,
    run: handleRun,
    clear: clearSteps,
    showYAML: () => setYamlOpen(true),
    defs,
    allowed,
    add,
  });

  useVimNav({
    items: steps,
    focusedId,
    setFocusedId,
    onDelete: removeStep,
    onExecute: handleRun,
    canExecute: canRun,
    executing: running,
    itemRefs: stepRefs,
  });

  const items: React.ReactNode[] = [];
  steps.forEach((step, i) => {
    const def = stepDef(step.run);
    if (!def) return;
    const refusal = splitRefusal(
      step.error,
      def.method?.fields.map((f) => f.name) ?? [],
    );
    items.push(
      <StepCard
        key={step.id}
        ref={(el) => {
          if (el) stepRefs.current.set(step.id, el);
          else stepRefs.current.delete(step.id);
        }}
        index={i + 1}
        def={def}
        status={stepStatus(def, step)}
        focused={focusedId === step.id}
        error={refusal.rest}
        target={step.target}
        onTargetChange={(t) => setTarget(step.id, t)}
        onRemove={() => removeStep(step.id)}
        onMove={(by) => moveStep(step.id, by)}
        first={i === 0}
        last={i === steps.length - 1}
        onFocusCard={() => setFocusedId(step.id)}
        developer={developer}
      >
        <StepInputs
          step={step}
          def={def}
          errors={refusal.fields}
          onChange={(data) => setWith(step.id, data)}
        />
      </StepCard>,
    );
    const jobId = (step.result as { job_id?: unknown } | undefined)?.job_id;
    if (step.result != null || step.traceId) {
      items.push(
        <RunLinks
          key={`${step.id}-links`}
          jobId={typeof jobId === "string" ? jobId : undefined}
          traceId={step.traceId}
          className="-mt-1 mb-1 px-1"
        />,
      );
    }
    if (step.result != null) {
      items.push(
        <div
          key={`${step.id}-result`}
          className="space-y-2"
          ref={(el) => {
            if (el) resultRefs.current.set(step.id, el);
            else resultRefs.current.delete(step.id);
          }}
        >
          <ResultCard
            run={step.run}
            method={def.method}
            title={def.title}
            result={step.result}
            onAction={async (action, name) => {
              if (action !== "objectstore.delete") return;
              try {
                await deleteFileByName(name);
              } catch {
                // The list does not change, which shows that it failed.
              }
            }}
          />
          {typeof jobId === "string" && <JobChain jobId={jobId} />}
        </div>,
      );
    }
  });

  return (
    <ContentArea>
      <PageHeader
        title="Plans"
        subtitle="A plan runs its steps in order. A read starts on each agent; a write or an action runs only on the hosts that you pick."
        actions={
          <>
            <Checkbox
              id="developer-details"
              label="Developer details"
              checked={developer}
              onChange={(e) => setDeveloper(e.target.checked)}
            />
            <Button
              variant="secondary"
              size="sm"
              disabled={steps.length === 0}
              onClick={() => setYamlOpen(true)}
            >
              <FileCode className="h-4 w-4" />
              Export YAML
            </Button>
          </>
        }
      />

      <div className="grid grid-cols-12 gap-6">
        {/* The list stays in view as the plan grows, and scrolls on its own
            when it is taller than the window, so each method is reachable. */}
        <aside className="col-span-12 self-start md:sticky md:top-20 md:col-span-4 md:max-h-[calc(100vh-6rem)] md:overflow-y-auto md:pr-1">
          <SectionLabel>
            <TextLink to="/behaviors">Behaviors</TextLink>
          </SectionLabel>
          <Text variant="muted" as="p" className="mb-2">
            Pick a method of a behavior to add it as a step.
          </Text>
          <div className="mb-3">
            <KindLegend />
          </div>
          <StepPicker steps={defs} allowed={allowed} onAdd={add} />
        </aside>

        <div className="col-span-12 md:col-span-8">
          <SectionLabel>Steps</SectionLabel>
          {steps.length === 0 ? (
            <EmptyState message="A plan is the steps of one change, each a method of a behavior or of the controller. Pick a method in the list of the behaviors to add it as a step." />
          ) : (
            <>
              <PlanPreflight check={check} role={role.label} />
              <div className="space-y-3">{items}</div>
              <RunBar
                summary={summary}
                ready={canRun}
                running={running}
                hasRun={hasRun}
                onRun={handleRun}
                onReset={resetSteps}
                onClear={clearSteps}
              />
              <div className="h-24" />
            </>
          )}
        </div>
      </div>

      <PlanYAML
        open={yamlOpen}
        onClose={() => setYamlOpen(false)}
        yaml={planYAML(steps, stepDef)}
      />
    </ContentArea>
  );
}
