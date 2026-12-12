import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useLayoutEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import { flushSync } from "react-dom";
import {
  Link as RouterLink,
  useParams,
  useSearchParams,
} from "react-router-dom";

import {
  automationJsonFieldText,
  automationJsonText,
} from "../api/automation-json.ts";
import { ApiError, useBaseUrlVersion } from "../api/client.ts";
import { problemCode } from "../api/problem.ts";
import type {
  Automation,
  AutomationComparison,
  AutomationAdmissionCause,
  AutomationConditionDecision,
  AutomationDefinition,
  AutomationHistoryEntry,
  AutomationHistorySummary,
  AutomationRun,
  AutomationSkip,
  AutomationTrigger,
  Collection,
  AutomationDeviceFact,
} from "../api/types.ts";
import { Button } from "../components/button.tsx";
import { Card } from "../components/card.tsx";
import { EmptyRow } from "../components/empty-row.tsx";
import { ErrorBox } from "../components/error-box.tsx";
import { Facts } from "../components/facts.tsx";
import { Label } from "../components/label.tsx";
import { linkClass } from "../components/link-styles.ts";
import { PageHeader } from "../components/page-header.tsx";
import { RawJson } from "../components/raw-json.tsx";
import { Section } from "../components/section.tsx";
import { StatusChip } from "../components/status-chip.tsx";
import { Switch } from "../components/switch.tsx";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "../components/table.tsx";
import { AutomationCard } from "../features/automations/automation-card";
import {
  automationDetailOptions,
  automationDetailSchema,
  invalidateAutomationHistory,
  reconcileAutomation,
} from "../features/automations/automation-queries";
import {
  automationReferenceIds,
  blockedSkipId,
  manualRunProblem,
  replaceEnablement,
  startManualRun,
  useEntityLabels,
} from "../features/automations/automation-requests";
import { ConditionEvaluationView } from "../features/automations/detail/execution-evidence";
import { StepExecutionTimeline } from "../features/automations/detail/execution-timeline";
import { useAutomationHistory } from "../features/automations/detail/use-automation-history";
import { fromSavedAutomation } from "../features/automations/document";
import { developmentAutomationPath } from "../features/automations/paths";
import {
  skipReasonNote,
  valueFailureLabel,
} from "../features/automations/run-evidence";
import { Canvas } from "../features/dashboards/canvas";
import { useOptionalWorkspace } from "../features/workspace/workspace";
import {
  assertNever,
  describeAutomationSteps,
} from "./automation-step-tree.ts";
import AutomationStepTree, {
  AutomationConditionTree,
  AutomationVariables,
} from "./automation-step-tree.tsx";

/** Entity reference in a Trigger or Step: always a link to the Entity page,
    labeled with the resolved name when the lookup found one. */
const AutomationEntityLink = ({
  entityId,
  labels,
}: {
  entityId: string;
  labels: ReadonlyMap<string, string>;
}) => {
  const name = labels.get(entityId);
  return (
    <RouterLink
      to={`/entities/${entityId}`}
      className={linkClass}
      title={entityId}
    >
      {name ?? entityId}
    </RouterLink>
  );
};

/** One comparison as `pointer operator operand`, e.g. `value eq true`. */
const comparisonText = (comparison: AutomationComparison): string =>
  `${comparison.value_pointer} ${comparison.operator} ${JSON.stringify(comparison.operand)}`;

const triggerDescription = (trigger: AutomationTrigger): ReactNode => {
  switch (trigger.kind) {
    case "cron": {
      return trigger.expression;
    }
    case "entity_event": {
      return <>event name {trigger.event_name}</>;
    }
    case "held_state": {
      return (
        <>
          held for <span>{trigger.for_seconds} seconds</span> · comparisons{" "}
          <span>{trigger.comparisons.map(comparisonText).join(" and ")}</span>
        </>
      );
    }
    case "observation": {
      return (
        <>
          dispositions {(trigger.dispositions ?? []).join(", ") || "—"}
          {(trigger.comparisons?.length ?? 0) > 0 && (
            <>
              {" "}
              · comparisons{" "}
              {trigger.comparisons?.map(comparisonText).join(" and ")}
            </>
          )}
          {(trigger.previous_comparisons?.length ?? 0) > 0 && (
            <>
              {" "}
              · previous comparisons{" "}
              {trigger.previous_comparisons?.map(comparisonText).join(" and ")}
            </>
          )}
        </>
      );
    }
    default: {
      return assertNever(trigger);
    }
  }
};

/** Readable Triggers: each one is an alternative reason the Automation starts. */
const AutomationTriggerList = ({
  triggers,
  labels,
}: {
  triggers: AutomationTrigger[];
  labels: ReadonlyMap<string, string>;
}) => {
  if (triggers.length === 0) {
    return (
      <p className="text-muted-foreground text-label">No automatic triggers</p>
    );
  }
  return (
    <ul className="mt-1 grid gap-2">
      {triggers.map((trigger) => (
        <Card asChild size="compact" key={trigger.id} className="py-2">
          <li>
            <div className="flex flex-wrap items-center gap-2">
              <StatusChip status={trigger.kind} />
              <span className="text-label font-mono">{trigger.id}</span>
              {trigger.kind !== "cron" && (
                <>
                  <span className="text-muted-foreground text-label">
                    matches
                  </span>
                  <AutomationEntityLink
                    entityId={trigger.entity_id}
                    labels={labels}
                  />
                </>
              )}
            </div>
            <p className="text-label mt-1 font-mono">
              {triggerDescription(trigger)}
            </p>
          </li>
        </Card>
      ))}
    </ul>
  );
};

/** Retained Fact evidence rows, shared by a Run and a Skip. An Entity Event
    Fact reports its event name and carries no Observation value. */
const deviceFactRows = (
  fact: AutomationDeviceFact,
  labels: ReadonlyMap<string, string>
): [string, ReactNode][] => {
  const common: [string, ReactNode][] = [
    ["Fact id", fact.fact_id],
    ["Fact family", fact.family],
    [
      "Fact entity",
      <AutomationEntityLink
        key="Fact entity"
        entityId={fact.entity_id}
        labels={labels}
      />,
    ],
    ["Fact emitted", fact.emitted_at],
  ];
  switch (fact.family) {
    case "observation": {
      return [
        ...common,
        ["Observation id", fact.observation_id],
        ["Disposition", fact.disposition],
        ["Reported value", automationJsonFieldText(fact, "value")],
        [
          "Previous value",
          "previous_value" in fact
            ? automationJsonFieldText(fact, "previous_value")
            : "— (not reported)",
        ],
      ];
    }
    case "entity_event": {
      return [
        ...common,
        ["Event id", fact.event_id],
        ["Event name", fact.name],
        ["Reported value", "— (an Entity Event Fact carries no value)"],
      ];
    }
    default: {
      return assertNever(fact);
    }
  }
};

const causeRows = (
  cause: AutomationAdmissionCause,
  labels: ReadonlyMap<string, string>
): [string, ReactNode][] => {
  switch (cause.kind) {
    case "manual": {
      return [["Admission cause", "manual"]];
    }
    case "invocation": {
      return [
        ["Admission cause", "invocation"],
        [
          "Parent Automation",
          <RouterLink
            key="Parent Automation"
            className={linkClass}
            to={developmentAutomationPath(cause.parent_automation_id)}
          >
            {cause.parent_automation_id}
          </RouterLink>,
        ],
        [
          "Parent Run",
          <RouterLink
            key="Parent Run"
            className={linkClass}
            to={developmentAutomationPath(
              cause.parent_automation_id,
              cause.parent_run_id
            )}
          >
            {cause.parent_run_id}
          </RouterLink>,
        ],
        ["Parent Step", cause.parent_step_id],
      ];
    }
    case "schedule": {
      return [["Admission cause", "schedule"]];
    }
    case "device_fact": {
      return deviceFactRows(cause.fact, labels);
    }
    case "held_state": {
      return [
        ["Held trigger", cause.evidence.trigger_id],
        ["Hold started", cause.evidence.started_at],
        ["Hold due", cause.evidence.due_at],
      ];
    }
    default: {
      return assertNever(cause);
    }
  }
};

const ConditionDecisionView = ({
  decision,
}: {
  decision: AutomationConditionDecision;
}) => {
  switch (decision.mode) {
    case "not_configured": {
      return <p>Admission Conditions not configured.</p>;
    }
    case "not_evaluated": {
      return <p>Admission Conditions not evaluated.</p>;
    }
    case "bypassed": {
      return <p>Admission Conditions bypassed.</p>;
    }
    case "evaluated": {
      return (
        <>
          <p>Admission Conditions: {decision.evaluation.result}</p>
          <ConditionEvaluationView evaluation={decision.evaluation} />
        </>
      );
    }
    default: {
      return assertNever(decision);
    }
  }
};

const runOutcomeRows = (run: AutomationRun): [string, ReactNode][] => {
  switch (run.status) {
    case "running": {
      return [
        ["Completed at", "— (not complete yet)"],
        ["Failure", "—"],
      ];
    }
    case "succeeded": {
      return [
        ["Completed at", run.completed_at],
        ["Failure", "—"],
      ];
    }
    case "failed":
    case "interrupted": {
      return [
        ["Completed at", run.completed_at],
        ["Failure", run.failure_code],
      ];
    }
    default: {
      return assertNever(run);
    }
  }
};

const historySummaryStatus = (summary: AutomationHistorySummary): string => {
  switch (summary.kind) {
    case "run": {
      return summary.status;
    }
    case "skip": {
      return summary.reason;
    }
    default: {
      return assertNever(summary);
    }
  }
};

const RunInitialization = ({ run }: { run: AutomationRun }) => {
  if (run.data_evidence === "legacy_unavailable") {
    return (
      <p>Value evidence unavailable (created before expression support).</p>
    );
  }
  const initialization = run.value_initialization;
  if (!initialization) {
    return <p>No initialization recorded yet.</p>;
  }
  return (
    <>
      <p>
        {initialization.kind} at {initialization.recorded_at}
      </p>
      {initialization.kind === "failed" && (
        <p>
          Initialization failure: {valueFailureLabel(initialization.failure)}
        </p>
      )}
      <details>
        <summary className="cursor-pointer">Exact initialization JSON</summary>
        <pre className="text-label max-h-96 overflow-auto font-mono break-all whitespace-pre-wrap">
          {automationJsonText(initialization)}
        </pre>
      </details>
    </>
  );
};

/** One Run: header facts, Fact evidence, ordered Step executions, and the
    immutable definition snapshot the Run executed. */
const AutomationRunView = ({
  run,
  labels,
}: {
  run: AutomationRun;
  labels: ReadonlyMap<string, string>;
}) => (
  <div>
    <div className="flex flex-wrap items-center gap-2">
      <StatusChip label="run" status={run.status} />
      <StatusChip label="cause" status={run.cause.kind} />
      <span className="text-muted-foreground text-label">
        revision {run.revision}
      </span>
    </div>
    <Facts
      rows={[
        ["Run id", run.id],
        ["Automation", run.automation_name],
        ["Started at", run.started_at],
        ...runOutcomeRows(run),
        [
          "Matched triggers",
          run.matched_trigger_ids.length > 0
            ? run.matched_trigger_ids.join(", ")
            : "none (a manual Run starts without one)",
        ],
      ]}
    />
    <div className="mt-2">
      <Facts rows={causeRows(run.cause, labels)} />
    </div>
    <ConditionDecisionView decision={run.condition_decision} />
    <h3 className="text-body mt-4 font-semibold">Run value initialization</h3>
    <RunInitialization run={run} />
    <h3 className="text-body mt-4 font-semibold">Step executions</h3>
    <p className="text-muted-foreground text-label">
      One zero-based sequence across all Step kinds. Only durably reached Steps
      appear; absence does not establish why a Step was not reached. Expected
      due times are diagnostic UTC timestamps, not countdowns or timer
      authority. Reserved Command, attempt and invocation IDs do not prove
      admission or dispatch. Missing external detail does not change retained
      outcomes.
    </p>
    <StepExecutionTimeline run={run} />
    <h3 className="text-body mt-4 font-semibold">Definition snapshot</h3>
    <AutomationTriggerList triggers={run.snapshot.triggers} labels={labels} />
    <AutomationVariables
      variables={run.snapshot.variables}
      expressions={run.snapshot.variables_expr}
    />
    {run.snapshot.conditions && (
      <AutomationConditionTree
        condition={run.snapshot.conditions}
        labels={labels}
      />
    )}
    <AutomationStepTree steps={run.snapshot.steps} labels={labels} />
    <RawJson value={run} code={automationJsonText(run)} title="Raw Run JSON" />
  </div>
);

/** One Skip: the matched Fact, its reason, and the Trigger snapshots that matched. */
const AutomationSkipView = ({
  skip,
  labels,
}: {
  skip: AutomationSkip;
  labels: ReadonlyMap<string, string>;
}) => (
  <div>
    <div className="flex flex-wrap items-center gap-2">
      <StatusChip label="skip" status={skip.reason} />
      <StatusChip label="cause" status={skip.cause.kind} />
      <span className="text-muted-foreground text-label">
        revision {skip.revision}
      </span>
    </div>
    <p className="text-muted-foreground text-label mt-1.5">
      {skipReasonNote(skip.reason)}
    </p>
    <Facts
      rows={[
        ["Skip id", skip.id],
        ["Automation", skip.automation_name],
        ["Skipped at", skip.skipped_at],
        ...causeRows(skip.cause, labels),
      ]}
    />
    <ConditionDecisionView decision={skip.condition_decision} />
    <h3 className="text-body mt-4 font-semibold">Matched Triggers</h3>
    <AutomationTriggerList triggers={skip.matched_triggers} labels={labels} />
    <RawJson
      value={skip}
      code={automationJsonText(skip)}
      title="Raw Skip JSON"
    />
  </div>
);

/** One retained history entry: exactly one of Run or Skip is present. */
const AutomationHistoryEntryView = ({
  entry,
  labels,
}: {
  entry: AutomationHistoryEntry;
  labels: ReadonlyMap<string, string>;
}) => {
  switch (entry.kind) {
    case "run": {
      return <AutomationRunView run={entry.run} labels={labels} />;
    }
    case "skip": {
      return <AutomationSkipView skip={entry.skip} labels={labels} />;
    }
    default: {
      return assertNever(entry);
    }
  }
};

/** Plain-language explanation for a failed manual Run POST. The POST is
    non-idempotent, so the caller needs to know whether a Run may exist. */
const manualRunFailure = (error: unknown): string | null => {
  if (blockedSkipId(error)) {
    return "This Run was blocked. Hearth recorded a Skip in history.";
  }
  switch (manualRunProblem(error)) {
    case "busy": {
      return "This Automation already has a running Run, so no Run was created (409 automation_busy).";
    }
    case "admission_unavailable": {
      return "Automation admission is closed, so no Run was created (503 admission_unavailable).";
    }
    case "not_found": {
      return "This Automation no longer exists (404 not_found), so no Run was created.";
    }
    default: {
      return null;
    }
  }
};

const savedAuthoringDocument = (automation: Automation | null) => {
  try {
    return automation ? fromSavedAutomation(automation).document : null;
  } catch {
    return null;
  }
};

const AutomationDetailHeader = ({
  automation,
  automationId,
  editing,
  error,
  loading,
  onRefresh,
  onCloseDraft,
}: {
  automation: Automation | null;
  automationId: string;
  editing: boolean;
  error: Error | null;
  loading: boolean;
  onRefresh: () => void;
  onCloseDraft?: () => void;
}) => (
  <>
    <PageHeader
      title={automation?.definition.name ?? "Automation"}
      description={
        <span className="text-label font-mono break-all">{automationId}</span>
      }
    >
      {automation && (
        <StatusChip
          status={automation.definition.enabled ? "enabled" : "disabled"}
        />
      )}
      {automation && (
        <StatusChip label="revision" status={String(automation.revision)} />
      )}
      <Button size="default" variant="outline" onClick={onRefresh}>
        Refresh
      </Button>
      {loading && (
        <span className="text-muted-foreground text-label">Loading…</span>
      )}
    </PageHeader>
    {error && <ErrorBox error={error} />}
    {error && automation && (
      <output>Automation not refreshed. Showing the last result.</output>
    )}
    {editing && <Canvas automationEditing onClose={onCloseDraft} />}
  </>
);

const AutomationEnablementCard = ({
  automation,
  conflictNotice,
  editing,
  error,
  loading,
  onToggle,
  stepSummary,
  toggleError,
  toggling,
}: {
  automation: Automation;
  conflictNotice: string | null;
  editing: boolean;
  error: Error | null;
  loading: boolean;
  onToggle: (enabled: boolean) => void;
  stepSummary: ReturnType<typeof describeAutomationSteps>;
  toggleError: Error | null;
  toggling: boolean;
}) => {
  const { definition } = automation;
  const uncertain = toggleError !== null && !(toggleError instanceof ApiError);
  return (
    <Card size="compact">
      <Facts
        rows={[
          ["Name", definition.name],
          ["Enabled", definition.enabled ? "yes" : "no"],
          ["Revision", String(automation.revision)],
          ["Created at", automation.created_at],
          ["Updated at", automation.updated_at],
          ["Triggers", String(definition.triggers.length)],
          ["Defined Steps", String(stepSummary.stepCount)],
          ["Commands", String(stepSummary.commandCount)],
          ["Notifications", String(stepSummary.notificationCount)],
          ["Functions", String(stepSummary.functionCount)],
        ]}
      />
      <div className="mt-3 flex items-center gap-2">
        <Switch
          id="automation-enabled"
          checked={definition.enabled}
          // A stale revision must not stay actionable.
          disabled={
            editing || toggling || loading || error !== null || uncertain
          }
          onCheckedChange={onToggle}
        />
        <Label htmlFor="automation-enabled" className="text-label">
          Enabled
        </Label>
        <span className="text-muted-foreground text-label font-mono">
          PUT /v1/automations/{"{id}"}
        </span>
      </div>
      <p className="text-muted-foreground text-label mt-1.5">
        Enablement governs automatic Runs; a manual Run works either way.
      </p>
      {conflictNotice && (
        <p
          role="alert"
          className="border-warning/35 bg-warning/10 text-warning text-label mt-2 rounded-md border px-2 py-1.5"
        >
          {conflictNotice}
        </p>
      )}
      {toggleError && <ErrorBox error={toggleError} />}
    </Card>
  );
};

const AutomationManualRunCard = ({
  editing,
  labels,
  onRun,
  runError,
  runStarting,
  startedRun,
}: {
  editing: boolean;
  labels: ReadonlyMap<string, string>;
  onRun: () => void;
  runError: Error | null;
  runStarting: boolean;
  startedRun: AutomationRun | null;
}) => (
  <Card size="compact">
    <div className="flex items-center justify-between gap-2">
      <span className="text-label font-medium">Manual Run</span>
      <span className="text-muted-foreground text-label font-mono">
        POST /v1/automations/{"{id}"}/runs
      </span>
    </div>
    <p className="text-muted-foreground text-label mt-1.5">
      Starts one Run from the current definition snapshot. Each accepted request
      creates a distinct Run and there is no idempotency key, so an unconfirmed
      request is never retried: check the history before running again.
    </p>
    <div className="mt-3">
      <Button
        size="default"
        disabled={runStarting || !!editing}
        onClick={onRun}
      >
        {runStarting ? "Starting…" : "Run now"}
      </Button>
    </div>
    {runError && (
      <div className="mt-3">
        <ErrorBox error={runError} />
        <p className="text-muted-foreground text-label">
          {manualRunFailure(runError) ??
            "No Run outcome was confirmed for this request."}{" "}
          The POST was issued once and not retried.
        </p>
      </div>
    )}
    {startedRun && (
      <div className="mt-3">
        <AutomationRunView run={startedRun} labels={labels} />
        {startedRun.status === "running" && (
          <p className="text-muted-foreground text-label mt-2">
            Steps continue in the background: refresh the history below to
            follow them.
          </p>
        )}
      </div>
    )}
  </Card>
);

const AutomationDefinitionSections = ({
  definition,
  labels,
  stepSummary,
}: {
  definition: AutomationDefinition;
  labels: ReadonlyMap<string, string>;
  stepSummary: ReturnType<typeof describeAutomationSteps>;
}) => (
  <>
    <Section title="Triggers">
      <AutomationTriggerList triggers={definition.triggers} labels={labels} />
    </Section>

    <Section title="Steps">
      <AutomationVariables
        variables={definition.variables}
        expressions={definition.variables_expr}
      />
      {stepSummary.functionCount > 0 && (
        <p className="text-muted-foreground text-label">
          Function Steps use the exact-JSON inspector in the stack builder.
          Untouched arguments and contract fingerprints are preserved.
        </p>
      )}
      {stepSummary.notificationCount > 0 && (
        <p className="text-muted-foreground text-label">
          Notification Steps are editable in the stack builder. Enablement
          changes preserve the complete definition.
        </p>
      )}
      {definition.conditions && (
        <>
          <h3 className="text-body font-semibold">Admission Conditions</h3>
          <AutomationConditionTree
            condition={definition.conditions}
            labels={labels}
          />
        </>
      )}
      <AutomationStepTree steps={definition.steps} labels={labels} />
    </Section>
  </>
);

const AutomationHistorySection = ({
  entry,
  entryError,
  entryLoading,
  history,
  historyError,
  historyLoading,
  labels,
  onNextPage,
  onRefresh,
  onSelectEntry,
  selectedEntryId,
  showHistory,
}: {
  entry: AutomationHistoryEntry | null;
  entryError: Error | null;
  entryLoading: boolean;
  history: Collection<AutomationHistorySummary> | null;
  historyError: Error | null;
  historyLoading: boolean;
  labels: ReadonlyMap<string, string>;
  onNextPage: (cursor: string) => void;
  onRefresh: () => void;
  onSelectEntry: (entryId: string) => void;
  selectedEntryId: string | undefined;
  showHistory: boolean;
}) => {
  if (!showHistory) {
    return null;
  }
  return (
    <Section title="History">
      <div className="flex flex-wrap items-center gap-2">
        <Button size="default" variant="outline" onClick={onRefresh}>
          Refresh history
        </Button>
        {historyLoading && (
          <span className="text-muted-foreground text-label">Loading…</span>
        )}
      </div>
      <p className="text-muted-foreground text-label mt-1.5">
        Newest first, Runs and Skips together. Select an entry id to load its
        recorded detail.
      </p>
      {historyError && <ErrorBox error={historyError} />}
      {historyError && history && (
        <output>History not refreshed. Showing the last result.</output>
      )}
      {history && (
        <>
          <Table className="mt-3" aria-label="Automation history">
            <TableHeader>
              <TableRow>
                <TableHead>Kind</TableHead>
                <TableHead>Recorded</TableHead>
                <TableHead>Status / reason</TableHead>
                <TableHead>Revision</TableHead>
                <TableHead>Entry id</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {history.items.length === 0 && (
                <EmptyRow
                  colSpan={5}
                  message="No Runs or Skips recorded yet."
                />
              )}
              {history.items.map((summary) => (
                <TableRow
                  key={summary.id}
                  className={
                    summary.id === selectedEntryId ? "bg-muted/50" : undefined
                  }
                >
                  <TableCell>
                    <StatusChip status={summary.kind} />
                  </TableCell>
                  <TableCell className="text-muted-foreground text-label font-mono">
                    {summary.recorded_at}
                  </TableCell>
                  <TableCell>
                    <StatusChip status={historySummaryStatus(summary)} />
                  </TableCell>
                  <TableCell className="text-label font-mono">
                    {summary.revision}
                  </TableCell>
                  <TableCell className="max-w-[18rem]">
                    <Button
                      variant="link"
                      size="default"
                      className="font-mono"
                      aria-current={
                        summary.id === selectedEntryId ? "true" : undefined
                      }
                      onClick={() => onSelectEntry(summary.id)}
                    >
                      {summary.id}
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
          {history.next_cursor && (
            <Button
              size="default"
              variant="outline"
              className="mt-2"
              onClick={() => {
                const cursor = history.next_cursor;
                if (cursor) {
                  onNextPage(cursor);
                }
              }}
            >
              Next page
            </Button>
          )}
        </>
      )}
      {selectedEntryId && (
        <Card size="compact" className="mt-4">
          {entryLoading && (
            <p className="text-muted-foreground text-label">Loading entry…</p>
          )}
          {entryError && <ErrorBox error={entryError} />}
          {entryError && entry && (
            <output>Entry not refreshed. Showing the last result.</output>
          )}
          {entry && (
            <AutomationHistoryEntryView entry={entry} labels={labels} />
          )}
        </Card>
      )}
    </Section>
  );
};

// Development walks every Step. Keep the original exact-JSON object when
// supported, and clear any earlier actionable definition on an unknown Step.
const selectDevelopmentAutomation = (automation: Automation) =>
  automationDetailSchema.safeParse(automation).success ? automation : null;

const visibleAutomation = (
  data: Automation | null,
  error: Error | null
): Automation | null =>
  error !== null && problemCode(error) === "not_found" ? null : data;

const historyIsVisible = (
  data: Automation | null,
  history: Collection<AutomationHistorySummary> | null,
  historyError: Error | null
): boolean => data !== null || history !== null || historyError !== null;

const AutomationDefinitionView = ({
  automation,
  authoringDocument,
  conflictNotice,
  definition,
  editing,
  error,
  labels,
  loading,
  onRun,
  onToggle,
  runError,
  runStarting,
  startedRun,
  stepSummary,
  toggleError,
  toggling,
  workspace,
}: {
  automation: Automation;
  authoringDocument: ReturnType<typeof savedAuthoringDocument>;
  conflictNotice: string | null;
  definition: AutomationDefinition;
  editing: boolean;
  error: Error | null;
  labels: ReadonlyMap<string, string>;
  loading: boolean;
  onRun: () => void;
  onToggle: (enabled: boolean) => void;
  runError: Error | null;
  runStarting: boolean;
  startedRun: AutomationRun | null;
  stepSummary: ReturnType<typeof describeAutomationSteps>;
  toggleError: Error | null;
  toggling: boolean;
  workspace: ReturnType<typeof useOptionalWorkspace>;
}) => (
  <>
    {!editing && authoringDocument && (
      <AutomationCard
        document={authoringDocument}
        automationId={automation.id}
        entityLabels={labels}
        headingLevel={2}
        onEdit={
          workspace ? () => workspace.selectAutomation(automation) : undefined
        }
      />
    )}
    <div className="mt-3 grid gap-3 lg:grid-cols-2">
      <AutomationEnablementCard
        automation={automation}
        conflictNotice={conflictNotice}
        editing={editing}
        error={error}
        loading={loading}
        onToggle={onToggle}
        stepSummary={stepSummary}
        toggleError={toggleError}
        toggling={toggling}
      />
      <AutomationManualRunCard
        editing={editing}
        labels={labels}
        onRun={onRun}
        runError={runError}
        runStarting={runStarting}
        startedRun={startedRun}
      />
    </div>
    <AutomationDefinitionSections
      definition={definition}
      labels={labels}
      stepSummary={stepSummary}
    />
  </>
);

const useAutomationActions = ({
  automation,
  automationId,
  baseVersion,
  refresh,
  selectEntry,
  setHistoryCursor,
}: {
  automation: Automation | null;
  automationId: string;
  baseVersion: number;
  refresh: () => Promise<boolean>;
  selectEntry: (entryId: string | undefined) => void;
  setHistoryCursor: (cursor: string | undefined) => void;
}) => {
  const client = useQueryClient();
  const [runStarting, setRunStarting] = useState(false);
  const [startedRun, setStartedRun] = useState<AutomationRun | null>(null);
  const [runError, setRunError] = useState<Error | null>(null);
  const [toggling, setToggling] = useState(false);
  const [toggleError, setToggleError] = useState<Error | null>(null);
  const [conflictNotice, setConflictNotice] = useState<string | null>(null);
  const active = useRef(true);
  // The user can navigate history while a manual Run is being admitted.
  const latestSelectEntry = useRef(selectEntry);
  useLayoutEffect(() => {
    latestSelectEntry.current = selectEntry;
    active.current = true;
    return () => {
      active.current = false;
    };
  }, [selectEntry]);

  /** Start exactly one manual Run. Each accepted POST creates a distinct Run
      and the endpoint has no idempotency key, so this issues at most one
      request and never retries an ambiguous failure. */
  const runNow = async () => {
    setRunStarting(true);
    setRunError(null);
    setStartedRun(null);
    let run: AutomationRun | null = null;
    let failure: Error | null = null;
    try {
      run = await startManualRun(automationId);
    } catch (error_) {
      failure = error_ instanceof Error ? error_ : new Error(String(error_));
    }
    if (run || blockedSkipId(failure)) {
      if (active.current) {
        // Detach the old page before refetching active history.
        flushSync(() => {
          setStartedRun(run);
          setHistoryCursor(undefined);
        });
        latestSelectEntry.current(undefined);
      }
      void invalidateAutomationHistory(client, baseVersion, automationId);
    }
    if (!active.current) {
      return;
    }
    setRunStarting(false);
    if (failure) {
      setRunError(failure);
    }
  };

  /** Enable or disable through a full replacement: the API takes the whole
      definition plus the revision this change was based on. A stale revision is
      reported and the current definition is refetched rather than overwritten. */
  const setEnabled = async (enabled: boolean) => {
    // A definition reported absent (404) is not a baseline to mutate from, and
    // a request already in flight owns the switch until it settles.
    if (!automation || toggling) {
      return;
    }
    const current = automation;
    setToggling(true);
    setToggleError(null);
    setConflictNotice(null);
    let failure: Error | null = null;
    try {
      const updated = await replaceEnablement(current, enabled);
      await reconcileAutomation(client, baseVersion, updated);
    } catch (error_) {
      failure = error_ instanceof Error ? error_ : new Error(String(error_));
    }
    if (!active.current) {
      return;
    }
    if (failure && problemCode(failure) === "revision_conflict") {
      setConflictNotice(
        "Revision conflict (409 revision_conflict): another writer replaced this Automation, so " +
          "enablement was not changed."
      );
      await refresh();
      if (!active.current) {
        return;
      }
    } else if (failure) {
      setToggleError(
        failure instanceof ApiError
          ? failure
          : new Error(
              "Hearth couldn't confirm the enablement change. Refresh to check the current definition before trying again."
            )
      );
    }
    setToggling(false);
  };

  return {
    conflictNotice,
    refreshDefinition: async () => {
      if ((await refresh()) && active.current) {
        setToggleError(null);
      }
    },
    runError,
    runNow,
    runStarting,
    setEnabled,
    startedRun,
    toggleError,
    toggling,
  };
};

const AutomationDetailContent = ({
  automationId,
  baseVersion,
}: {
  automationId: string;
  baseVersion: number;
}) => {
  const workspace = useOptionalWorkspace();
  const [searchParams] = useSearchParams();
  const linkedEntryId = searchParams.get("history_id") ?? undefined;

  const result = useQuery({
    ...automationDetailOptions(baseVersion, automationId),
    select: selectDevelopmentAutomation,
  });
  const { data = null, isFetching: loading, refetch } = result;
  const error = loading ? null : result.error;
  const refresh = async () => {
    const { isSuccess } = await refetch({ cancelRefetch: false });
    return isSuccess;
  };

  const {
    entry,
    entryError,
    entryLoading,
    goToNextHistoryPage,
    history,
    historyError,
    historyLoading,
    refreshHistoryAndSelection,
    selectEntry,
    selectedEntryId,
    setHistoryCursor,
  } = useAutomationHistory({ automationId, linkedEntryId });

  // A failed definition refresh keeps the previous read in `data`, but a
  // `not_found` means the current Automation is gone: treat it as absent for the
  // header, definition, actions, and raw JSON. Retained history is read from its
  // own endpoint and stays visible.
  const automation = visibleAutomation(data, error);
  const definition: AutomationDefinition | undefined = automation?.definition;

  const {
    conflictNotice,
    refreshDefinition,
    runError,
    runNow,
    runStarting,
    setEnabled,
    startedRun,
    toggleError,
    toggling,
  } = useAutomationActions({
    automation,
    automationId,
    baseVersion,
    refresh,
    selectEntry,
    setHistoryCursor,
  });

  // A definition 404 must not hide retained history, so the History section
  // renders when either read produced something to show.
  const showHistory = historyIsVisible(data, history, historyError);
  const labels = useEntityLabels(
    useMemo(
      () => automationReferenceIds(definition, entry, startedRun),
      [definition, entry, startedRun]
    )
  );
  const stepSummary = describeAutomationSteps(definition?.steps ?? []);
  const authoringDocument = useMemo(
    () => savedAuthoringDocument(automation),
    [automation]
  );
  const editing =
    workspace?.automationDraft?.base?.automation_id === automationId;

  return (
    <div>
      <AutomationDetailHeader
        automation={automation}
        automationId={automationId}
        editing={editing}
        error={error}
        loading={loading}
        onRefresh={refreshDefinition}
        onCloseDraft={workspace?.closeDraft}
      />
      {result.data === null && !loading && !error && (
        <p role="alert">
          This Automation cannot be shown here. It contains an unsupported Step.
        </p>
      )}
      {automation && definition && (
        <AutomationDefinitionView
          automation={automation}
          authoringDocument={authoringDocument}
          conflictNotice={conflictNotice}
          definition={definition}
          editing={editing}
          error={error}
          labels={labels}
          loading={loading}
          onRun={runNow}
          onToggle={setEnabled}
          runError={runError}
          runStarting={runStarting}
          startedRun={startedRun}
          stepSummary={stepSummary}
          toggleError={toggleError}
          toggling={toggling}
          workspace={workspace}
        />
      )}
      <AutomationHistorySection
        entry={entry}
        entryError={entryError}
        entryLoading={entryLoading}
        history={history}
        historyError={historyError}
        historyLoading={historyLoading}
        labels={labels}
        onNextPage={goToNextHistoryPage}
        onRefresh={refreshHistoryAndSelection}
        onSelectEntry={selectEntry}
        selectedEntryId={selectedEntryId}
        showHistory={showHistory}
      />
      {automation && definition && (
        <RawJson
          value={automation}
          code={automationJsonText(automation)}
          title="Raw automation JSON"
        />
      )}
    </div>
  );
};

const AutomationDetailPage = () => {
  const { automationId = "" } = useParams();
  const baseVersion = useBaseUrlVersion();
  return (
    <AutomationDetailContent
      key={`${automationId}:${baseVersion}`}
      baseVersion={baseVersion}
      automationId={automationId}
    />
  );
};

export default AutomationDetailPage;
