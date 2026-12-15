import type {
  AutomationAdmissionCause,
  AutomationHistorySummary,
  AutomationSkipReason,
} from "../../api/types";
import { shiftDay, zonedDay, zonedDayName } from "../../lib/zoned-time";
import { clockTime, skipOutcome } from "./plain-run-wording";
import type { RunTone } from "./plain-run-wording";

/**
 * Compact wording for the library and grouping rules for Activity.
 */
export interface HistoryRowWords {
  tone: RunTone;
  /** "Ran", "Failed", "Didn't run: the Only if check said no". */
  outcome: string;
  /** An unrecognised status or reason, shown as its exact code. */
  code?: string;
  /** Still running: the dot breathes (Pending). */
  pending: boolean;
  /** A plain success, which may wait inside a collapsed run of them. */
  ordinary: boolean;
}

const runOutcomes: Record<string, { outcome: string; tone: RunTone }> = {
  succeeded: { outcome: "Ran", tone: "neutral" },
  failed: { outcome: "Failed", tone: "error" },
  interrupted: { outcome: "Stopped", tone: "warn" },
  running: { outcome: "Running", tone: "info" },
};
const skipReasons = new Set<string>([
  "conditions_false",
  "conditions_unknown",
  "automation_busy",
  "stale_fact",
] satisfies AutomationSkipReason[]);

/** Group device starts by the reporting Entity. */
export const startSignature = (cause: AutomationAdmissionCause): string =>
  cause.kind === "device_fact"
    ? `device_fact:${cause.fact.entity_id}`
    : cause.kind;

/**
 * The start most entries share among those a Trigger began: a schedule, a
 * held State, or one Entity's reports. Manual and parent starts never count.
 */
export const usualStart = (
  summaries: readonly AutomationHistorySummary[]
): string | undefined => {
  const counts = new Map<string, number>();
  for (const { cause } of summaries) {
    if (cause.kind !== "manual" && cause.kind !== "invocation") {
      const signature = startSignature(cause);
      counts.set(signature, (counts.get(signature) ?? 0) + 1);
    }
  }
  let usual: [string, number] | undefined;
  for (const entry of counts) {
    if (!usual || entry[1] > usual[1]) {
      usual = entry;
    }
  }
  return usual?.[0];
};

export const historyRowWords = (
  summary: AutomationHistorySummary,
  usual?: string
): HistoryRowWords => {
  if (summary.kind === "run") {
    const known = runOutcomes[summary.status];
    if (!Object.hasOwn(runOutcomes, summary.status)) {
      return {
        tone: "warn",
        outcome: "Ended",
        code: summary.status,
        pending: false,
        ordinary: false,
      };
    }
    return {
      ...known,
      pending: summary.status === "running",
      ordinary:
        summary.status === "succeeded" &&
        summary.condition_mode !== "bypassed" &&
        summary.cause.kind !== "manual" &&
        summary.cause.kind !== "invocation" &&
        (usual === undefined || startSignature(summary.cause) === usual),
    };
  }
  if (!skipReasons.has(summary.reason)) {
    return {
      tone: "warn",
      outcome: "Didn't run",
      code: summary.reason,
      pending: false,
      ordinary: false,
    };
  }
  // An Only if "no" is the Automation working as designed; the others are not.
  const designed = summary.reason === "conditions_false";
  return {
    tone: designed ? "neutral" : "warn",
    outcome: skipOutcome(summary.reason),
    pending: false,
    ordinary: false,
  };
};

export interface HistoryDay<T> {
  /** The local day's start, or "earlier" for entries with no readable time. */
  key: string;
  /** "Today", "Yesterday", "Wed, Nov 25" */
  label: string;
  items: T[];
}

const dayLabel = (
  day: string,
  first: number,
  now: Date,
  zone: string | undefined
): string => {
  const today = zonedDay(now, zone);
  if (day === today) {
    return "Today";
  }
  if (day === shiftDay(today, -1)) {
    return "Yesterday";
  }
  return zonedDayName(first, zone, day.slice(0, 4) !== today.slice(0, 4));
};

/**
 * Newest-first entries under one heading per calendar day in the household's
 * zone: Today, Yesterday, then the day itself. A Run at 11:30 PM household
 * time belongs to that household day wherever the browser is. A run log is read
 * by day, so the conversation list's week and month buckets would hide which
 * night a Run belongs to. Entries keep their order; one with no readable time
 * goes under Earlier, at the end.
 */
export const historyDays = <T extends { recorded_at: string }>(
  items: readonly T[],
  now: Date,
  zone: string | undefined
): HistoryDay<T>[] => {
  const days = new Map<string, { first: number; items: T[] }>();
  const undated: T[] = [];
  for (const item of items) {
    const time = Date.parse(item.recorded_at);
    if (Number.isNaN(time)) {
      undated.push(item);
      continue;
    }
    const key = zonedDay(time, zone);
    const day = days.get(key);
    if (day) {
      day.items.push(item);
    } else {
      days.set(key, { first: time, items: [item] });
    }
  }
  const result = [...days].map(([key, day]) => ({
    key,
    label: dayLabel(key, day.first, now, zone),
    items: day.items,
  }));
  return undated.length > 0
    ? [...result, { key: "earlier", label: "Earlier", items: undated }]
    : result;
};

/**
 * A run of more plain successes than this in a row shows its newest and folds
 * the rest into one line. A daily Automation never reaches it, and a
 * busy motion light's evening reads as one time and a count.
 */
export const ordinaryRunLimit = 3;

export type HistoryLine<T> =
  | { type: "row"; item: T }
  | {
      type: "more";
      /** `more/` and the first hidden entry's id. */
      id: string;
      items: T[];
    };

/**
 * One day's entries with each long run of plain successes collapsed after its
 * newest. Problems and unusual starts always stay visible; the list
 * keeps a run holding the selected entry expanded.
 */
export const collapseOrdinary = <T extends { id: string }>(
  items: readonly T[],
  ordinary: (item: T) => boolean
): HistoryLine<T>[] => {
  const lines: HistoryLine<T>[] = [];
  let streak: T[] = [];
  const flush = () => {
    if (streak.length > ordinaryRunLimit) {
      const [first, ...rest] = streak;
      lines.push(
        { type: "row", item: first },
        { type: "more", id: `more/${rest[0].id}`, items: rest }
      );
    } else {
      lines.push(...streak.map((item) => ({ type: "row" as const, item })));
    }
    streak = [];
  };
  for (const item of items) {
    if (ordinary(item)) {
      streak.push(item);
    } else {
      flush();
      lines.push({ type: "row", item });
    }
  }
  flush();
  return lines;
};

/** "9:02 PM – 11:48 PM": when a collapsed run began and ended, oldest first. */
export const spanText = (
  items: readonly { recorded_at: string }[],
  zone: string | undefined
): string => {
  const newest = items[0]?.recorded_at;
  const oldest = items.at(-1)?.recorded_at;
  return newest && oldest
    ? `${clockTime(oldest, zone)} – ${clockTime(newest, zone)}`
    : "";
};
