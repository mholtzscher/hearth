import type {
  ActivityEvidence,
  AutomationHistorySummary,
  AutomationSkipReason,
} from "../../api/types";

const reasons: Record<AutomationSkipReason, string> = {
  conditions_false: "The Only if check said no",
  conditions_unknown: "The Only if check couldn't be answered",
  automation_busy: "Already running",
  stale_fact: "The matching report came too late",
};

const explanations: Record<NonNullable<ActivityEvidence["context"]>, string> = {
  command_failed: "Command failed",
  waiting: "Waiting",
  core_stopping: "Hearth was shutting down",
  core_restarted: "Hearth restarted",
  executor_fault: "Hearth hit an internal fault",
};

export const activityContext = (
  summary: AutomationHistorySummary,
  labels?: ReadonlyMap<string, string>
): string => {
  if (summary.kind === "skip") {
    return Object.hasOwn(reasons, summary.reason)
      ? reasons[summary.reason]
      : summary.reason;
  }
  if (summary.context) {
    return explanations[summary.context];
  }
  const { cause } = summary;
  switch (cause.kind) {
    case "manual": {
      return summary.condition_mode === "bypassed"
        ? "Manual · Check bypassed"
        : "Manual";
    }
    case "invocation": {
      return "Another Automation";
    }
    case "schedule": {
      return "Schedule";
    }
    case "sequence": {
      return "Sequence completed";
    }
    case "held_state": {
      return "Held State";
    }
    default: {
      return labels?.get(cause.fact.entity_id) ?? "Device report";
    }
  }
};

export const activityDuration = (
  summary: AutomationHistorySummary,
  now: number
): string | undefined => {
  if (summary.kind !== "run" || !summary.started_at) {
    return undefined;
  }
  const end =
    summary.status === "running" ? now : Date.parse(summary.completed_at ?? "");
  const elapsed = end - Date.parse(summary.started_at);
  if (!Number.isFinite(elapsed) || elapsed < 0) {
    return undefined;
  }
  if (elapsed < 1000) {
    return "<1s";
  }
  const seconds = Math.floor(elapsed / 1000);
  return seconds < 60
    ? `${seconds}s`
    : `${Math.floor(seconds / 60)}m ${seconds % 60}s`;
};
