import { automationJsonFieldSource } from "../../api/automation-json";
import type { JsonPath } from "../../api/automation-json";
import type {
  AutomationSkipReason,
  AutomationAdmissionCause,
  AutomationBranchCondition,
  AutomationConditionEvaluation,
  AutomationConditionNodeResult,
  AutomationHistoryEntry,
  AutomationStep,
  AutomationStepExecution,
  AutomationTrigger,
} from "../../api/types";
import { sameZonedDay, zonedClock, zonedDateTime } from "../../lib/zoned-time";
import { dateTimeReading } from "./date-time-wording";
import { assertNever } from "./definition-tree";
import {
  plainCondition,
  plainTrigger,
  readingPhrase,
  unsafeNumber,
} from "./plain-wording";
import type { Phrase, PlainFacts, PlainPart } from "./plain-wording";
import { delayDueAt, skipReasonNote, valueFailureLabel } from "./run-evidence";

/**
 * Household words for what a retained Run or Skip recorded at each node. Each
 * line says only what the evidence establishes. A matching State can be an
 * optimistic update, and provider acceptance does not establish delivery.
 */

export const waitEnded = (
  started: string,
  completed: string,
  zone: string | undefined
): string => {
  const end = new Date(completed);
  const clock = end.toLocaleTimeString(undefined, {
    timeZone: zone,
    timeStyle: "medium",
  });
  if (sameZonedDay(started, completed, zone)) {
    return `Wait ended at ${clock}`;
  }
  const date = end.toLocaleDateString(undefined, {
    timeZone: zone,
    month: "short",
    day: "numeric",
  });
  return `Wait ended ${date} at ${clock}`;
};

/** The status tone: the dot's color, and the words' color for warn and error. */
export type RunTone = "ok" | "error" | "warn" | "info" | "neutral";

export interface RunWords {
  tone: RunTone;
  /** A word or two for the outcome, such as "Done" or "Failed". */
  outcome: string;
  /** What the evidence shows, in household words. */
  evidence?: Phrase;
  /** The exact failure or reason code, shown secondarily. */
  code?: string;
}

/** A recorded instant's time of day in the household's zone, as "5:30 PM". */
export const clockTime = (instant: string, zone: string | undefined): string =>
  zonedClock(instant, zone);

/**
 * A recorded instant in the household's zone: the time alone on the same
 * household day as `now`, else with a short date.
 */
export const runTime = (
  instant: string,
  now: Date,
  zone: string | undefined
): string =>
  sameZonedDay(instant, now, zone)
    ? zonedClock(instant, zone)
    : zonedDateTime(instant, zone);

const interruptionWords: Record<string, string> = {
  core_stopping: "Hearth was shutting down",
  core_restarted: "Hearth restarted",
  executor_fault: "Hearth hit an internal fault",
};
/** Command failure codes, from Core's Command outcomes and pre-dispatch checks. */
const commandFailureWords: Record<string, string> = {
  outcome_timeout: "Sent, but no confirmation arrived in time",
  upstream_rejected: "The device rejected it",
  adapter_unhealthy: "Not sent: the device's connection to Hearth was down",
  entity_disabled: "Not sent: the device is disabled in Hearth",
  entity_not_found: "Not sent: the device no longer exists in Hearth",
  invalid_command: "Not sent: Hearth refused it as invalid",
  internal_error: "Hearth failed while handling it",
};
const notificationFailureWords: Record<string, string> = {
  destination_not_found: "Not sent: the destination no longer exists",
  notification_admission_closed: "Not sent: Hearth was shutting down",
};
const unknownReasonWords: Record<string, string> = {
  entity_missing: "no longer exists",
  state_missing: "has never reported",
  pointer_missing: "didn't report that value",
  type_mismatch: "reported an unexpected value",
  evidence_expired: "had a reading that was too old",
  evidence_in_future: "had a reading timed in the future",
};
const branchFailureWords: Record<string, string> = {
  branch_condition_unknown: "Couldn't answer: a reading was missing or too old",
  branch_state_read_failed: "Couldn't read the devices in time",
  branch_snapshot_incomplete: "Couldn't read every device",
  branch_state_corrupt: "A stored reading was damaged",
};

const stopped = (reason: string | undefined, evidence?: Phrase): RunWords => {
  const words = reason ? interruptionWords[reason] : undefined;
  const said = words ? [words] : evidence;
  return {
    tone: "warn",
    outcome: "Stopped",
    ...(said ? { evidence: said } : {}),
    ...(reason ? { code: reason } : {}),
  };
};
const failed = (
  evidence: Phrase | undefined,
  code: string | undefined
): RunWords => ({
  tone: "error",
  outcome: "Failed",
  ...(evidence ? { evidence } : {}),
  ...(code ? { code } : {}),
});
const done = (evidence: Phrase | undefined): RunWords => ({
  tone: "ok",
  outcome: "Done",
  ...(evidence ? { evidence } : {}),
});
const running = (evidence: Phrase | undefined): RunWords => ({
  tone: "info",
  outcome: "Running",
  ...(evidence ? { evidence } : {}),
});

type ExecutionOf<Kind extends AutomationStepExecution["kind"]> = Extract<
  AutomationStepExecution,
  { kind: Kind }
>;

const commandWords = (execution: ExecutionOf<"command">): RunWords => {
  const { evidence } = execution;
  if ("value_failure" in evidence && evidence.value_failure) {
    return failed(
      ["Couldn't work out what to send"],
      valueFailureLabel(evidence.value_failure)
    );
  }
  switch (execution.phase) {
    case "running": {
      return running(["Waiting for the result"]);
    }
    case "succeeded": {
      if (evidence.command_outcome === "satisfied") {
        return { tone: "ok", outcome: "Matching state reported" };
      }
      return evidence.command_outcome === "dispatched"
        ? { tone: "warn", outcome: "Command sent · unconfirmed" }
        : done(undefined);
    }
    case "failed": {
      const code = evidence.reason_code;
      if (code === "entity_unavailable") {
        return {
          tone: "error",
          outcome: "Failed: the device was unavailable",
          code,
        };
      }
      const words = code ? commandFailureWords[code] : undefined;
      return failed(words ? [words] : undefined, code);
    }
    case "interrupted": {
      return stopped(evidence.reason_code);
    }
    default: {
      return assertNever(execution);
    }
  }
};

const notificationWords = (
  execution: ExecutionOf<"notification">
): RunWords => {
  const { evidence } = execution;
  if ("value_failure" in evidence && evidence.value_failure) {
    return failed(
      ["Couldn't work out the message"],
      valueFailureLabel(evidence.value_failure)
    );
  }
  switch (execution.phase) {
    case "running": {
      return running(["Sending"]);
    }
    case "succeeded": {
      return evidence.outcome === "accepted"
        ? { tone: "warn", outcome: "Message accepted · delivery unknown" }
        : done(undefined);
    }
    case "failed": {
      if (evidence.outcome === "unknown") {
        return {
          tone: "warn",
          outcome: "May have been sent",
          evidence: ["Hearth couldn't confirm the provider accepted it"],
          ...(evidence.reason_code ? { code: evidence.reason_code } : {}),
        };
      }
      const code = evidence.reason_code;
      let words = code ? notificationFailureWords[code] : undefined;
      if (!words && evidence.outcome === "rejected") {
        words = "The provider rejected it";
      } else if (!words && evidence.outcome === "not_sent") {
        words = "Not sent";
      }
      return failed(words ? [words] : undefined, code);
    }
    case "interrupted": {
      return stopped(evidence.reason_code);
    }
    default: {
      return assertNever(execution);
    }
  }
};

const delayWords = (
  execution: ExecutionOf<"delay">,
  step: AutomationStep | undefined,
  now: Date,
  zone: string | undefined
): RunWords => {
  const due = delayDueAt(execution, step);
  switch (execution.phase) {
    case "running": {
      return due === undefined
        ? running(undefined)
        : {
            tone: "info",
            outcome: `Waiting until ${runTime(new Date(due).toISOString(), now, zone)}`,
          };
    }
    case "succeeded": {
      return {
        tone: "ok",
        outcome: waitEnded(execution.started_at, execution.completed_at, zone),
      };
    }
    case "interrupted": {
      return stopped(execution.evidence.reason_code, [
        "Stopped while waiting; waits don't resume",
      ]);
    }
    case "failed": {
      return failed(undefined, execution.evidence.reason_code);
    }
    default: {
      return assertNever(execution);
    }
  }
};

const subAutomationWords = (
  execution: ExecutionOf<"sub_automation">,
  step: AutomationStep | undefined
): RunWords => {
  const target =
    step?.kind === "sub_automation" ? step.automation_id : undefined;
  const link = (entry: string, text: string): PlainPart =>
    target ? { history: { automation: target, entry, text } } : text;
  const { evidence } = execution;
  const child =
    "child_run_id" in evidence
      ? link(evidence.child_run_id, "Its Run")
      : undefined;
  switch (execution.phase) {
    case "running": {
      return running(child ? [child, " is going"] : undefined);
    }
    case "succeeded": {
      return done(child ? [child, " finished"] : undefined);
    }
    case "interrupted": {
      return stopped(
        "reason_code" in evidence ? evidence.reason_code : undefined
      );
    }
    case "failed": {
      if ("child_status" in evidence) {
        return failed(
          [
            child ?? "Its Run",
            evidence.child_status === "failed" ? " failed" : " was interrupted",
          ],
          evidence.child_failure_code
        );
      }
      if ("skip_id" in evidence) {
        return failed(
          [
            link(evidence.skip_id, "Didn't start"),
            evidence.reason_code === "conditions_false"
              ? ": its Only if check said no"
              : ": its Only if check couldn't be answered",
          ],
          evidence.reason_code
        );
      }
      if ("reason_code" in evidence) {
        return failed(
          [
            evidence.reason_code === "automation_busy"
              ? "Didn't start: it was already running"
              : "Didn't start: it no longer exists",
          ],
          evidence.reason_code
        );
      }
      return failed(undefined, undefined);
    }
    default: {
      return assertNever(execution);
    }
  }
};

/** Function, variables and State reads: their outcome and exact codes only. */
const quietWords = (
  execution: ExecutionOf<"function" | "read_state" | "set_variables">
): RunWords => {
  const { evidence } = execution;
  const failure =
    "value_failure" in evidence && evidence.value_failure
      ? valueFailureLabel(evidence.value_failure)
      : undefined;
  const reason =
    "reason_code" in evidence && typeof evidence.reason_code === "string"
      ? evidence.reason_code
      : undefined;
  if (
    execution.kind === "function" &&
    "invocation_outcome" in evidence &&
    evidence.invocation_outcome === "unknown"
  ) {
    return {
      tone: "warn",
      outcome: "Result unknown",
      evidence: ["It may have taken effect"],
      ...(reason ? { code: reason } : {}),
    };
  }
  switch (execution.phase) {
    case "running": {
      return running(undefined);
    }
    case "succeeded": {
      return done(undefined);
    }
    case "failed": {
      return failed(undefined, failure ?? reason);
    }
    case "interrupted": {
      return stopped(reason);
    }
    default: {
      return assertNever(execution);
    }
  }
};

// Checks

const conditionsById = (root: AutomationBranchCondition) => {
  const found = new Map<string, AutomationBranchCondition>();
  const visit = (condition: AutomationBranchCondition) => {
    found.set(condition.id, condition);
    if (condition.kind === "all" || condition.kind === "any") {
      for (const child of condition.children) {
        visit(child);
      }
    } else if (condition.kind === "not") {
      visit(condition.child);
    }
  };
  visit(root);
  return found;
};

// Only translate a recorded number into household units when parsing preserved it.
export const recordedReading = <
  Key extends "selected_value" | "value" | "output",
>(
  facts: PlainFacts,
  entityId: string,
  pointer: string,
  source: Record<Key, unknown>,
  key: Key
): Phrase | undefined => {
  const value = source[key];
  if (typeof value === "number") {
    const token = automationJsonFieldSource(source, key);
    if (
      unsafeNumber(value) ||
      (token !== undefined && token !== String(value))
    ) {
      return undefined;
    }
  }
  return readingPhrase(facts, entityId, pointer, value);
};

/**
 * What a check read, leaf by leaf: "Garage door was 40 % open". A reading
 * Hearth cannot word falls back to the exact selected value.
 */
export const readingsPhrase = (
  facts: PlainFacts,
  root: AutomationBranchCondition,
  nodes: readonly AutomationConditionNodeResult[]
): Phrase | undefined => {
  const conditions = conditionsById(root);
  const phrases: Phrase[] = [];
  for (const node of nodes) {
    if (node.kind === "date_time") {
      const result = node.result === "true" ? "matched" : "did not match";
      phrases.push([`${dateTimeReading(node)} ${result}`]);
      continue;
    }
    const condition = conditions.get(node.id);
    if (node.kind !== "entity_state" || condition?.kind !== "entity_state") {
      continue;
    }
    if (node.result === "unknown") {
      const words = unknownReasonWords[node.unknown_reason];
      phrases.push(
        words
          ? [{ entity: condition.entity_id }, ` ${words}`]
          : [
              { entity: condition.entity_id },
              ": ",
              { expression: node.unknown_reason },
            ]
      );
      continue;
    }
    const reading = recordedReading(
      facts,
      condition.entity_id,
      condition.value_pointer,
      node,
      "selected_value"
    );
    if (reading) {
      phrases.push(reading);
      continue;
    }
    const token = automationJsonFieldSource(node, "selected_value");
    const entity = { entity: condition.entity_id };
    if (token === undefined && unsafeNumber(node.selected_value)) {
      phrases.push([entity, ": exact reading unavailable"]);
      continue;
    }
    phrases.push([
      entity,
      " read ",
      { expression: token ?? JSON.stringify(node.selected_value) ?? "null" },
    ]);
  }
  if (phrases.length === 0) {
    return undefined;
  }
  return phrases.flatMap((phrase, index) =>
    index === 0 ? [...phrase] : ["; ", ...phrase]
  );
};

type CheckExecution = ExecutionOf<"if" | "choose">;
type Readings = (
  condition: AutomationBranchCondition | undefined,
  result: AutomationConditionEvaluation | undefined
) => Phrase | undefined;

/** A check that could not answer: why, with what it read. */
const unansweredWords = (
  execution: CheckExecution,
  step: AutomationStep | undefined,
  readings: Readings
): RunWords => {
  const { evidence } = execution;
  const code = "failure_code" in evidence ? evidence.failure_code : undefined;
  const words = code ? branchFailureWords[code] : undefined;
  const lastEvaluation = evidence.evaluations.at(-1);
  let condition: AutomationBranchCondition | undefined;
  if (step?.kind === "if") {
    condition = step.conditions;
  } else if (
    step?.kind === "choose" &&
    lastEvaluation &&
    "branch_id" in lastEvaluation
  ) {
    condition = step.branches.find(
      (branch) => branch.id === lastEvaluation.branch_id
    )?.conditions;
  }
  const read = readings(condition, lastEvaluation?.evaluation);
  let said = read;
  if (words) {
    said = read ? [words, ". ", ...read] : [words];
  }
  return failed(said, code);
};

const chooseWords = (
  facts: PlainFacts,
  execution: ExecutionOf<"choose">,
  step: Extract<AutomationStep, { kind: "choose" }>,
  stepPath: JsonPath,
  triggers: readonly AutomationTrigger[]
): RunWords => {
  const { evidence } = execution;
  const deciding = evidence.evaluations.at(-1);
  const matched = evidence.outcome === "branch";
  const branchId = matched ? evidence.selected_branch_id : deciding?.branch_id;
  const branchIndex = step.branches.findIndex(
    (branch) => branch.id === branchId
  );
  const condition = step.branches[branchIndex]?.conditions;
  const read =
    condition && deciding && deciding.branch_id === branchId
      ? readingsPhrase(facts, condition, deciding.evaluation.nodes)
      : undefined;
  let detail = read;
  if (matched && condition) {
    const choice = plainCondition(
      facts,
      condition,
      [...stepPath, "branches", branchIndex, "conditions"],
      triggers
    );
    detail = read ? [...choice, ". ", ...read] : choice;
  }
  return {
    tone: "ok",
    outcome: matched
      ? "Matched"
      : `None matched, so ${step.default?.length ? "Otherwise ran" : "it carried on"}`,
    ...(detail ? { evidence: detail } : {}),
  };
};

const checkWords = (
  facts: PlainFacts,
  execution: CheckExecution,
  step: AutomationStep | undefined,
  stepPath: JsonPath,
  triggers: readonly AutomationTrigger[]
): RunWords => {
  const readings: Readings = (condition, result) =>
    condition && result
      ? readingsPhrase(facts, condition, result.nodes)
      : undefined;
  const { outcome } = execution.evidence;
  if (outcome === "unknown" || outcome === "error") {
    return unansweredWords(execution, step, readings);
  }
  if (execution.kind === "if" && step?.kind === "if") {
    const read = readings(
      step.conditions,
      execution.evidence.evaluations[0]?.evaluation
    );
    return {
      tone: "ok",
      outcome: outcome === "then" ? "Yes" : "No",
      ...(read ? { evidence: read } : {}),
    };
  }
  if (execution.kind === "choose" && step?.kind === "choose") {
    return chooseWords(facts, execution, step, stepPath, triggers);
  }
  return done(undefined);
};

/** One reached Step's outcome and evidence. */
export const executionWords = (
  facts: PlainFacts,
  execution: AutomationStepExecution,
  step: AutomationStep | undefined,
  stepPath: JsonPath,
  triggers: readonly AutomationTrigger[],
  now: Date,
  /** The household's IANA zone; undefined uses this device's. */
  zone: string | undefined
): RunWords => {
  switch (execution.kind) {
    case "command": {
      return commandWords(execution);
    }
    case "notification": {
      return notificationWords(execution);
    }
    case "delay": {
      return delayWords(execution, step, now, zone);
    }
    case "sub_automation": {
      return subAutomationWords(execution, step);
    }
    case "if":
    case "choose": {
      return checkWords(facts, execution, step, stepPath, triggers);
    }
    case "function":
    case "read_state":
    case "set_variables": {
      return quietWords(execution);
    }
    default: {
      return assertNever(execution);
    }
  }
};

// Start and admission

/** What started a Run, in words; matched Triggers are worded on the flow's When card. */
export const causeWords = (
  facts: PlainFacts,
  cause: AutomationAdmissionCause,
  triggers: readonly AutomationTrigger[]
): Phrase => {
  switch (cause.kind) {
    case "manual": {
      return ["Started by hand"];
    }
    case "schedule": {
      return ["Started by its schedule"];
    }
    case "invocation": {
      return [
        "Started by ",
        {
          history: {
            automation: cause.parent_automation_id,
            entry: cause.parent_run_id,
            text: "another Automation",
          },
        },
      ];
    }
    case "sequence": {
      const { stages, trigger_id: triggerId } = cause.evidence;
      if (stages.length === 1) {
        const trigger = triggers.find((item) => item.id === triggerId);
        const phrase = trigger && plainTrigger(facts, trigger);
        return phrase
          ? ["Started: ", ...phrase]
          : ["Sequence completed: 1 stage confirmed"];
      }
      return [`Sequence completed: ${stages.length} stages confirmed`];
    }
    case "device_fact": {
      const { fact } = cause;
      if (fact.family === "entity_event") {
        return [
          "Started when ",
          { entity: fact.entity_id },
          " sent ",
          { quote: fact.name.replaceAll(/[_-]+/gu, " ") },
        ];
      }
      const reading = recordedReading(facts, fact.entity_id, "", fact, "value");
      if (reading) {
        // "<Entity> was on" reads as "Started when <Entity> reported on".
        const [entity, ...rest] = reading;
        const words = rest.join("").replace(/^ was /u, " reported ");
        return ["Started when ", entity, words];
      }
      return ["Started by a report from ", { entity: fact.entity_id }];
    }
    default: {
      return assertNever(cause);
    }
  }
};

/** The admission check's answer, with what it read. */
export const admissionWords = (
  facts: PlainFacts,
  admission: "passed" | "not-passed" | "unknown" | "bypassed" | "not-evaluated",
  condition: AutomationBranchCondition | undefined,
  nodes: readonly AutomationConditionNodeResult[]
): RunWords => {
  const read = condition ? readingsPhrase(facts, condition, nodes) : undefined;
  switch (admission) {
    case "passed": {
      return {
        tone: "ok",
        outcome: "Yes",
        ...(read ? { evidence: read } : {}),
      };
    }
    case "not-passed": {
      return {
        tone: "neutral",
        outcome: "No, so nothing happened",
        ...(read ? { evidence: read } : {}),
        code: "conditions_false",
      };
    }
    case "unknown": {
      return {
        tone: "warn",
        outcome: "Couldn't tell, so nothing happened",
        ...(read ? { evidence: read } : {}),
        code: "conditions_unknown",
      };
    }
    case "bypassed": {
      return {
        tone: "ok",
        outcome: "Not checked",
        evidence: ["Started by hand with this check bypassed"],
      };
    }
    case "not-evaluated": {
      return { tone: "neutral", outcome: "Not checked" };
    }
    default: {
      return assertNever(admission);
    }
  }
};

/** A Skip that ended at the start: why no Run began. */
export const startSkipWords = (
  reason: "automation_busy" | "stale_fact"
): RunWords => ({
  tone: "warn",
  outcome:
    reason === "automation_busy"
      ? "Skipped: it was already running"
      : "Skipped: the report came too late",
  evidence: [skipReasonNote(reason)],
  code: reason,
});

/** A phrase as plain text, with each Entity as its label, for sentences such as the summary. */
export const phraseText = (
  phrase: Phrase,
  entityLabel: (id: string) => string | undefined,
  childName: (id: string) => string | undefined
): string =>
  phrase
    .map((part) => {
      if (typeof part === "string") {
        // Normalize generated unit spacing, never code or literal data.
        return part.replaceAll("\u00A0", " ");
      }
      if ("keyword" in part) {
        return part.keyword;
      }
      if ("entity" in part) {
        return entityLabel(part.entity) ?? part.entity;
      }
      if ("automation" in part) {
        return childName(part.automation) ?? part.automation;
      }
      if ("history" in part) {
        return part.history.text;
      }
      if ("quote" in part) {
        return `“${part.quote}”`;
      }
      if ("expression" in part) {
        return part.expression;
      }
      return "exactCondition" in part
        ? part.exactCondition.id
        : part.exactTrigger.id;
    })
    .join("");

export interface RunSummaryFacts {
  entry: AutomationHistoryEntry;
  /** The stopped or running Step's household name, or its id if unknown. */
  at: string | undefined;
  /** How many Steps the definition has, in every branch. */
  total: number;
  /** Today, for whether the entry's time needs its date. */
  now: Date;
  /** The household's IANA zone; undefined uses this device's. */
  zone: string | undefined;
}

/**
 * Why a Skip started no Run, as the graph's summary and the history list both
 * say it.
 */
export const skipOutcome = (reason: AutomationSkipReason): string => {
  switch (reason) {
    case "conditions_false": {
      return "Didn't run: the Only if check said no";
    }
    case "conditions_unknown": {
      return "Didn't run: the Only if check couldn't be answered";
    }
    case "automation_busy": {
      return "Didn't run: it was already running";
    }
    case "stale_fact": {
      return "Didn't run: the report that matched came too late";
    }
    default: {
      return assertNever(reason);
    }
  }
};

/** The outcome half of the summary, without its time. */
const runOutcome = ({
  entry,
  at,
  total,
}: Omit<RunSummaryFacts, "now" | "zone">): string => {
  if (entry.kind === "skip") {
    return `${skipOutcome(entry.skip.reason)}.`;
  }
  const { run } = entry;
  const count = run.executions.length;
  const ran = `${count} of ${total} ${total === 1 ? "step" : "steps"}`;
  const where = at ? ` at “${at}”` : "";
  switch (run.status) {
    case "succeeded": {
      return `Finished. ${ran} ran.`;
    }
    case "running": {
      return at
        ? `Running: “${at}”. ${ran} so far.`
        : `Running. ${ran} so far.`;
    }
    case "failed": {
      return at
        ? `Failed${where}. ${ran} ran.`
        : `Failed before any step ran (${run.failure_code}).`;
    }
    case "interrupted": {
      const reason = interruptionWords[run.failure_code];
      return `Stopped${where}${reason ? `: ${reason}` : ` (${run.failure_code})`}. ${ran} ran.`;
    }
    default: {
      return assertNever(run);
    }
  }
};

/**
 * One sentence for the whole entry, for the top of the graph and for any page
 * that lists history: when it began in local time, then its outcome, as
 * "Nov 6, 5:30 PM · Failed at “Lock Front door”. 3 of 24 steps ran." A Run
 * from today shows just its time.
 */
export const runSummary = (facts: RunSummaryFacts): string => {
  const { entry, now, zone } = facts;
  const began =
    entry.kind === "run" ? entry.run.started_at : entry.skip.skipped_at;
  return `${runTime(began, now, zone)} · ${runOutcome(facts)}`;
};
