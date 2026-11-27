import type {
  AutomationDefinition,
  AutomationSkipReason,
  AutomationStep,
  AutomationStepExecution,
  AutomationValueFailure,
} from "../../api/types";
import { assertNever, describeAutomationSteps } from "./definition-tree";

/**
 * Interpretation of retained Run and Skip evidence shared by the Development
 * history view and the Automation graph. Wording for households lives in
 * `plain-run-wording.ts`; these are the diagnostic facts both read.
 */

/** A value failure's code with the field or Condition it names. */
export const valueFailureLabel = (failure: AutomationValueFailure): string => {
  if (failure.field) {
    return `${failure.failure_code} · ${failure.field}`;
  }
  if (failure.condition_id) {
    return `${failure.failure_code} · condition ID ${failure.condition_id}`;
  }
  return failure.failure_code;
};

/** Plain-language meaning of a Skip reason (GLOSSARY.md: Automation Skip). */
export const skipReasonNote = (reason: AutomationSkipReason): string => {
  switch (reason) {
    case "automation_busy": {
      return "Matched while this Automation already had a running Run, so no second Run started.";
    }
    case "stale_fact": {
      return "Matched a Fact that was already too old to run, so no Run started. A Skip never queues execution.";
    }
    case "conditions_false": {
      return "Conditions were false, so no Run started.";
    }
    case "conditions_unknown": {
      return "Conditions could not be confirmed, so no Run started.";
    }
    default: {
      return assertNever(reason);
    }
  }
};

/** The Step a retained execution belongs to, from the Run's immutable snapshot. */
export const snapshotStep = (
  snapshot: AutomationDefinition,
  stepId: string
): AutomationStep | undefined => {
  const row = describeAutomationSteps(snapshot.steps).rows.find(
    (candidate) => candidate.type === "step" && candidate.step.id === stepId
  );
  return row?.type === "step" ? row.step : undefined;
};

/**
 * When a Delay is expected to finish, in epoch milliseconds: its start plus
 * the snapshot's duration. Diagnostic only; a wait never resumes after an
 * interruption.
 */
export const delayDueAt = (
  execution: Extract<AutomationStepExecution, { kind: "delay" }>,
  snapshot: AutomationDefinition
): number | undefined => {
  const step = snapshotStep(snapshot, execution.step_id);
  return step?.kind === "delay"
    ? Date.parse(execution.started_at) + step.duration_ms
    : undefined;
};
