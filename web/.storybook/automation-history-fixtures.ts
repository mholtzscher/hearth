import type {
  AutomationAdmissionCause,
  AutomationConditionDecision,
  AutomationConditionSummary,
  AutomationHistoryEntry,
  AutomationHistorySummary,
} from "../src/api/types";
import {
  goodnightBedside,
  goodnightClean,
  goodnightCold,
  goodnightGarage,
  goodnightGarageStopped,
  goodnightInterrupted,
  goodnightLockFailed,
  goodnightManual,
  goodnightRunning,
  hallwayFailed,
  hallwayManual,
  hallwayRunning,
  hallwaySkipped,
  hallwaySucceeded,
  porchDark,
  porchLight,
} from "./automation-run-fixtures";
import { entityId } from "./fixtures";

/**
 * History list summaries, as Core's list endpoint returns them newest first.
 * Where a detailed Run or Skip fixture exists, its summary carries the same id,
 * so selecting the row can draw that entry; the rest have no detail. Times sit
 * before the preview's fixed clock (2026-11-09T10:00:30Z).
 */

const conditionSummary = (
  decision: AutomationConditionDecision
): AutomationConditionSummary => {
  switch (decision.mode) {
    case "evaluated": {
      return {
        condition_mode: "evaluated",
        bypass_requested: false,
        condition_result: decision.evaluation.result,
      };
    }
    case "bypassed": {
      return { condition_mode: "bypassed", bypass_requested: true };
    }
    case "not_evaluated": {
      return { condition_mode: "not_evaluated", bypass_requested: false };
    }
    default: {
      return { condition_mode: "not_configured", bypass_requested: false };
    }
  }
};

/** The list row Core returns for a detailed entry. */
export const summaryOf = (
  entry: AutomationHistoryEntry
): AutomationHistorySummary => {
  if (entry.kind === "skip") {
    const { skip } = entry;
    return {
      id: skip.id,
      automation_id: skip.automation_id,
      automation_name: skip.automation_name,
      revision: skip.revision,
      cause: skip.cause,
      recorded_at: skip.skipped_at,
      ...conditionSummary(skip.condition_decision),
      kind: "skip",
      reason: skip.reason,
    };
  }
  const { run } = entry;
  return {
    id: run.id,
    automation_id: run.automation_id,
    automation_name: run.automation_name,
    revision: run.revision,
    cause: run.cause,
    recorded_at: run.started_at,
    ...conditionSummary(run.condition_decision),
    kind: "run",
    status: run.status,
  };
};

const synthId = (prefix: string, n: number) =>
  `${prefix}_01940000-0000-7000-8000-${String(n).padStart(12, "0")}`;

/** A Run with no detailed fixture, shaped like `like`'s summary. */
const runLike = (
  like: AutomationHistorySummary,
  n: number,
  recorded: string,
  status: "succeeded" | "failed" | "interrupted" = "succeeded",
  cause: AutomationHistorySummary["cause"] = like.cause
): AutomationHistorySummary => ({
  id: synthId("arn", n),
  automation_id: like.automation_id,
  automation_name: like.automation_name,
  revision: like.revision,
  cause,
  recorded_at: recorded,
  // A Run that started passed its check, or had none.
  ...(like.condition_mode === "not_configured"
    ? { condition_mode: "not_configured", bypass_requested: false }
    : {
        condition_mode: "evaluated",
        bypass_requested: false,
        condition_result: "true",
      }),
  kind: "run",
  status,
});

const newestFirst = (items: AutomationHistorySummary[]) =>
  items.toSorted((a, b) => b.recorded_at.localeCompare(a.recorded_at));

// Hallway light at dusk: one Run a day, one failure and one Only if "no".

const hallwayRun = summaryOf(hallwaySucceeded);
export const hallwayWeek = newestFirst([
  summaryOf(hallwayRunning),
  summaryOf(hallwaySucceeded),
  summaryOf(hallwayManual),
  summaryOf(hallwaySkipped),
  summaryOf(hallwayFailed),
  runLike(hallwayRun, 1, "2026-11-05T22:30:00Z"),
  runLike(hallwayRun, 2, "2026-11-04T22:30:00Z"),
  runLike(hallwayRun, 3, "2026-11-03T22:30:00Z"),
]);

// Porch light on motion: busy evenings, one failure among them.

const porchRun = summaryOf(porchDark);
const motionAt = (emitted: string): AutomationAdmissionCause => ({
  kind: "device_fact",
  fact: {
    fact_id: synthId("fct", Date.parse(emitted) % 100_000),
    family: "observation",
    entity_id: entityId(701),
    emitted_at: emitted,
    observation_id: synthId("obs", Date.parse(emitted) % 100_000),
    disposition: "applied",
    value: true,
    previous_value: false,
  },
});
/** Fourteen motion Runs over one evening, 18:04 to about 23:40. */
const porchEvening = (day: string, first: number, failAt?: number) =>
  Array.from({ length: 14 }, (_, index) => {
    const minutes = 4 + index * 24 + ((index * 7) % 11);
    const recorded = new Date(Date.parse(`${day}T23:00:00Z`) + minutes * 60_000)
      .toISOString()
      .replace(".000Z", "Z");
    return runLike(
      porchRun,
      first + index,
      recorded,
      index === failAt ? "failed" : "succeeded",
      motionAt(recorded)
    );
  });
export const porchNights = newestFirst([
  summaryOf(porchDark),
  summaryOf(porchLight),
  ...porchEvening("2026-11-08", 100).filter(
    (summary) => summary.recorded_at < "2026-11-09T04:00:00Z"
  ),
  ...porchEvening("2026-11-07", 200, 9),
  ...porchEvening("2026-11-06", 300),
]);

// Goodnight routine: a week of the detailed Runs, one still running.

export const goodnightEntries: readonly AutomationHistoryEntry[] = [
  goodnightRunning,
  goodnightClean,
  goodnightGarage,
  goodnightCold,
  goodnightBedside,
  goodnightLockFailed,
  goodnightManual,
  goodnightInterrupted,
  goodnightGarageStopped,
];
export const goodnightWeek = newestFirst(goodnightEntries.map(summaryOf));

/** Every detailed entry by id, for stories that draw a selected row. */
export const historyEntries: ReadonlyMap<string, AutomationHistoryEntry> =
  new Map(
    goodnightEntries.map((entry) => [
      entry.kind === "run" ? entry.run.id : entry.skip.id,
      entry,
    ])
  );

/** Entity names the summaries mention, as a host would pass them. */
export const historyEntityLabels: ReadonlyMap<string, string> = new Map([
  [entityId(701), "Porch sensor (Motion)"],
  [entityId(704), "Bedside button (Button)"],
]);

/** The Goodnight Run that failed at the lock, by its history id. */
export const goodnightLockFailedId = summaryOf(goodnightLockFailed).id;
/** Hallway's Run that failed, by its history id. */
export const hallwayFailedId = summaryOf(hallwayFailed).id;
/** Hallway's week without its failure: nothing for Problems to show. */
export const hallwayQuietWeek = hallwayWeek.filter(
  (summary) => summary.id !== hallwayFailedId
);
/** Hallway's Run still in progress, by its history id. */
export const hallwayRunningId = summaryOf(hallwayRunning).id;
