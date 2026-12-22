import type {
  AutomationAdmissionCause,
  AutomationBranchCondition,
  AutomationConditionEvaluation,
  AutomationConditionNodeResult,
  AutomationSkipReason,
  AutomationStep,
  AutomationStepExecution,
  AutomationTrigger,
} from "../../api/types";
import { dateTimeReading } from "./date-time-wording";
import { assertNever } from "./definition-tree";
import { recordedReading, runTime, waitEnded } from "./plain-run-wording";
import type { RunTone } from "./plain-run-wording";
import type { Phrase, PlainFacts } from "./plain-wording";
import { delayDueAt } from "./run-evidence";

/** One short line of Run evidence; the card's details carry the full explanation. */
export interface CardLine {
  tone: RunTone;
  words: Phrase;
  /** Still awaiting an outcome; drawn with the Pending pattern. */
  pending?: boolean;
}

/** Few-word reasons after "Failed: ", from Core's failure codes. */
const failureReasons: Record<string, string> = {
  entity_unavailable: "the device was unavailable",
  outcome_timeout: "no confirmation arrived in time",
  upstream_rejected: "the device rejected it",
  adapter_unhealthy: "the device's connection was down",
  entity_disabled: "the device is disabled",
  entity_not_found: "the device no longer exists",
  invalid_command: "Hearth refused it as invalid",
  internal_error: "Hearth failed while handling it",
  destination_not_found: "the destination no longer exists",
  notification_admission_closed: "Hearth was shutting down",
  provider_rejected: "the provider rejected it",
  branch_condition_unknown: "couldn't answer, a reading was missing",
  branch_state_read_failed: "couldn't read the devices",
  branch_snapshot_incomplete: "couldn't read every device",
  branch_state_corrupt: "a stored reading was damaged",
};
const stopReasons: Record<string, string> = {
  core_stopping: "Hearth was shutting down",
  core_restarted: "Hearth restarted",
  executor_fault: "Hearth hit an internal fault",
};

const line = (tone: RunTone, words: string, pending = false): CardLine => ({
  tone,
  words: [words],
  ...(pending ? { pending: true } : {}),
});
const failedLine = (reason: string | undefined): CardLine =>
  line("error", reason ? `Failed: ${reason}` : "Failed");
const failedFor = (code: string | undefined): CardLine =>
  failedLine(code ? failureReasons[code] : undefined);
const stoppedFor = (code: string | undefined): CardLine => {
  const reason = code ? stopReasons[code] : undefined;
  return line("warn", reason ? `Stopped: ${reason}` : "Stopped");
};

type ExecutionOf<Kind extends AutomationStepExecution["kind"]> = Extract<
  AutomationStepExecution,
  { kind: Kind }
>;

const reasonOf = (execution: AutomationStepExecution): string | undefined =>
  "reason_code" in execution.evidence &&
  typeof execution.evidence.reason_code === "string"
    ? execution.evidence.reason_code
    : undefined;
const valueFailed = (execution: AutomationStepExecution) =>
  "value_failure" in execution.evidence &&
  execution.evidence.value_failure !== undefined;

const notificationLine = (
  execution: ExecutionOf<"notification">
): CardLine | undefined => {
  const { evidence } = execution;
  if (execution.phase !== "failed") {
    return undefined;
  }
  if (valueFailed(execution)) {
    return failedLine("couldn't work out the message");
  }
  if ("outcome" in evidence && evidence.outcome === "unknown") {
    return line("warn", "May have been sent");
  }
  const code = reasonOf(execution);
  if (code && failureReasons[code]) {
    return failedFor(code);
  }
  if ("outcome" in evidence && evidence.outcome === "rejected") {
    return failedLine("the provider rejected it");
  }
  if ("outcome" in evidence && evidence.outcome === "not_sent") {
    return failedLine("it wasn't sent");
  }
  return failedLine(undefined);
};

const subAutomationLine = (
  execution: ExecutionOf<"sub_automation">
): CardLine | undefined => {
  const { evidence } = execution;
  if (execution.phase !== "failed") {
    return undefined;
  }
  if ("child_status" in evidence) {
    return failedLine(
      evidence.child_status === "failed"
        ? "its Run failed"
        : "its Run was interrupted"
    );
  }
  const code = "reason_code" in evidence ? evidence.reason_code : undefined;
  const words: Record<string, string> = {
    automation_busy: "Didn't start: it was already running",
    automation_not_found: "Didn't start: it no longer exists",
    conditions_false: "Didn't start: its Only if check said no",
    conditions_unknown: "Didn't start: its Only if check couldn't tell",
  };
  return code && words[code]
    ? line("warn", words[code])
    : failedLine(undefined);
};

/** The Condition with `id` inside `root`, at any depth. */
const conditionWithId = (
  root: AutomationBranchCondition,
  id: string
): AutomationBranchCondition | undefined => {
  const found: AutomationBranchCondition[] = [root];
  while (found.length > 0) {
    const next = found.pop();
    if (next?.id === id) {
      return next;
    }
    if (next?.kind === "all" || next?.kind === "any") {
      found.push(...next.children);
    } else if (next?.kind === "not") {
      found.push(next.child);
    }
  }
  return undefined;
};

/** "was 9.4 °C": the one State reading that decided a check, without its Entity. */
const decidingReading = (
  facts: PlainFacts,
  root: AutomationBranchCondition | undefined,
  evaluation: AutomationConditionEvaluation | undefined
): string | undefined => {
  const nodes = evaluation?.nodes ?? [];
  const [node] = nodes;
  if (nodes.length === 1 && node?.kind === "date_time") {
    return dateTimeReading(node);
  }
  if (
    !root ||
    nodes.length !== 1 ||
    node?.kind !== "entity_state" ||
    node.result === "unknown"
  ) {
    return undefined;
  }
  const condition = conditionWithId(root, node.id);
  if (condition?.kind !== "entity_state") {
    return undefined;
  }
  const phrase = recordedReading(
    facts,
    condition.entity_id,
    condition.value_pointer,
    node,
    "selected_value"
  );
  const words = phrase
    ?.slice(1)
    .filter((part): part is string => typeof part === "string")
    .join("")
    .trim();
  return words || undefined;
};
const answer = (words: string, reading: string | undefined): string =>
  reading ? `${words} · ${reading}` : words;

const checkLine = (
  facts: PlainFacts,
  execution: ExecutionOf<"if" | "choose">,
  step: AutomationStep | undefined
): CardLine => {
  const { evidence } = execution;
  if (evidence.outcome === "unknown" || evidence.outcome === "error") {
    return failedFor(evidence.failure_code);
  }
  if (execution.kind === "if" && step?.kind === "if") {
    return line(
      "ok",
      answer(
        execution.evidence.outcome === "then" ? "Yes" : "No",
        decidingReading(
          facts,
          step.conditions,
          execution.evidence.evaluations[0]?.evaluation
        )
      )
    );
  }
  if (execution.kind === "choose" && step?.kind === "choose") {
    const chosen = execution.evidence;
    const index =
      chosen.outcome === "branch"
        ? step.branches.findIndex(
            (branch) => branch.id === chosen.selected_branch_id
          )
        : -1;
    const deciding = chosen.evaluations.at(-1);
    const condition = step.branches.find(
      (branch) => branch.id === deciding?.branch_id
    )?.conditions;
    return line(
      "ok",
      answer(
        // The words echo the side the path took; the path shows which one.
        index >= 0 ? "Matched" : "Otherwise",
        decidingReading(facts, condition, deciding?.evaluation)
      )
    );
  }
  return line("ok", execution.evidence.outcome === "then" ? "Yes" : "No");
};

const successLine = (
  facts: PlainFacts,
  execution: Exclude<AutomationStepExecution, { kind: "if" | "choose" }>,
  step: AutomationStep | undefined,
  zone: string | undefined
): CardLine | undefined => {
  if (execution.phase !== "succeeded") {
    return undefined;
  }
  switch (execution.kind) {
    case "command": {
      if (execution.evidence.command_outcome === "satisfied") {
        return line("ok", "Matching state reported");
      }
      return execution.evidence.command_outcome === "dispatched"
        ? line("warn", "Command sent · unconfirmed")
        : undefined;
    }
    case "notification": {
      return execution.evidence.outcome === "accepted"
        ? line("warn", "Message accepted · delivery unknown")
        : undefined;
    }
    case "delay": {
      return step?.kind === "delay"
        ? line(
            "ok",
            waitEnded(execution.started_at, execution.completed_at, zone)
          )
        : undefined;
    }
    case "sub_automation": {
      return line("ok", "Its Run finished");
    }
    case "function": {
      return execution.evidence.invocation_outcome === "succeeded"
        ? line("ok", "Function succeeded")
        : undefined;
    }
    case "set_variables": {
      const count = Object.keys(execution.evidence.values).length;
      return line("ok", `Set ${count} variable${count === 1 ? "" : "s"}`);
    }
    case "read_state": {
      if (execution.evidence.unusable_reason) {
        return line("ok", "No usable reading");
      }
      if (step?.kind !== "read_state") {
        return undefined;
      }
      const words = recordedReading(
        facts,
        step.entity_id,
        step.value_pointer,
        execution.evidence,
        "output"
      );
      return words ? { tone: "ok", words } : undefined;
    }
    default: {
      return assertNever(execution);
    }
  }
};

/** The card line a reached Step adds, when the Run recorded a useful fact. */
export const executionCardLine = (
  facts: PlainFacts,
  execution: AutomationStepExecution,
  step: AutomationStep | undefined,
  now: Date,
  /** The household's IANA zone; undefined uses this device's. */
  zone: string | undefined
): CardLine | undefined => {
  if (execution.kind === "if" || execution.kind === "choose") {
    return checkLine(facts, execution, step);
  }
  if (execution.phase === "interrupted") {
    return stoppedFor(reasonOf(execution));
  }
  if (execution.phase === "running") {
    const due =
      execution.kind === "delay" ? delayDueAt(execution, step) : undefined;
    return due === undefined
      ? line("info", "Running", true)
      : line(
          "info",
          `Waiting until ${runTime(new Date(due).toISOString(), now, zone)}`,
          true
        );
  }
  if (
    execution.kind === "function" &&
    execution.evidence.invocation_outcome === "unknown"
  ) {
    return line("warn", "Result unknown");
  }
  if (execution.phase === "succeeded") {
    return successLine(facts, execution, step, zone);
  }
  if (execution.kind === "notification") {
    return notificationLine(execution);
  }
  if (execution.kind === "sub_automation") {
    return subAutomationLine(execution);
  }
  if (valueFailed(execution)) {
    return failedLine(
      execution.kind === "command"
        ? "couldn't work out what to send"
        : undefined
    );
  }
  return failedFor(reasonOf(execution));
};

/** The admission check's one line: its answer, and the reading when one decided it. */
export const admissionCardLine = (
  facts: PlainFacts,
  admission: "passed" | "not-passed" | "unknown" | "bypassed" | "not-evaluated",
  condition: AutomationBranchCondition | undefined,
  nodes: readonly AutomationConditionNodeResult[],
  evaluatedAt: string
): CardLine | undefined => {
  const reading = decidingReading(facts, condition, {
    evaluated_at: evaluatedAt,
    result: "true",
    nodes: [...nodes],
  });
  switch (admission) {
    case "passed": {
      return line("ok", answer("Yes", reading));
    }
    case "not-passed": {
      return line("neutral", answer("No", reading));
    }
    case "unknown": {
      return line("warn", "Couldn't tell");
    }
    case "bypassed": {
      return line("neutral", "Not checked: started by hand");
    }
    case "not-evaluated": {
      return undefined;
    }
    default: {
      return assertNever(admission);
    }
  }
};

/**
 * The start node's line, only when nothing on the card says how the entry
 * began: a manual or parent start, a sequence completion, or a Skip that never
 * reached the admission check.
 */
export const startCardLine = (
  cause: AutomationAdmissionCause,
  triggers: readonly AutomationTrigger[],
  skipReason: AutomationSkipReason | undefined
): CardLine | undefined => {
  if (skipReason === "automation_busy") {
    return line("warn", "Didn't start: it was already running");
  }
  if (skipReason === "stale_fact") {
    return line("warn", "Didn't start: the report came too late");
  }
  switch (cause.kind) {
    case "manual": {
      return line("neutral", "Started by hand");
    }
    case "invocation": {
      return {
        tone: "neutral",
        words: [
          "Started by ",
          {
            history: {
              automation: cause.parent_automation_id,
              entry: cause.parent_run_id,
              text: "another Automation",
            },
          },
        ],
      };
    }
    case "sequence": {
      return cause.evidence.stages.length === 1 &&
        triggers.some((trigger) => trigger.id === cause.evidence.trigger_id)
        ? undefined
        : line("neutral", "Sequence completed");
    }
    case "device_fact":
    case "schedule": {
      return undefined;
    }
    default: {
      return assertNever(cause);
    }
  }
};

/** The outcome in a word or two, for assistive technology when the card shows none. */
export const outcomeName: Record<
  | "done"
  | "failed"
  | "running"
  | "interrupted"
  | "skipped"
  | "not-reached"
  | "upcoming",
  string
> = {
  done: "done",
  failed: "failed",
  running: "running",
  interrupted: "stopped",
  skipped: "skipped",
  "not-reached": "not reached",
  upcoming: "not yet",
};
