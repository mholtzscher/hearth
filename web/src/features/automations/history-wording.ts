import type {
  AutomationAdmissionCause,
  AutomationHistorySummary,
  AutomationSkipReason,
} from "../../api/types";
import { shiftDay, zonedDay, zonedDayName } from "../../lib/zoned-time";
import { assertNever } from "./definition-tree";
import { clockTime, skipOutcome } from "./plain-run-wording";
import type { RunTone } from "./plain-run-wording";

/**
 * One history summary as a row says it: an outcome, and a few words on how it
 * started only when that is out of the ordinary. A summary carries no Steps,
 * so a row never says where a Run failed; the selected entry's detail does.
 */
export interface HistoryRowWords {
  tone: RunTone;
  /** "Ran", "Failed", "Didn't run: the Only if check said no". */
  outcome: string;
  /** An unrecognised status or reason, shown as its exact code. */
  code?: string;
  /** "started by hand, check bypassed" */
  note?: string;
  /** Still running: the dot breathes (Pending). */
  pending: boolean;
  /** A plain success, which may wait inside a collapsed run of them. */
  ordinary: boolean;
  /** Worth a look: shown by the Problems filter. */
  problem: boolean;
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

/** How an entry began, so the usual start can go unsaid. */
export const startSignature = (cause: AutomationAdmissionCause): string =>
  cause.kind === "device_fact"
    ? `device_fact:${cause.fact.entity_id}`
    : cause.kind;

/**
 * The start most entries share among those a Trigger began: a schedule, a
 * hold, or one Entity's reports. Manual and parent starts never count.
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

const startNote = (
  cause: AutomationAdmissionCause,
  usual: string | undefined,
  entityLabel: (id: string) => string | undefined
): string | undefined => {
  switch (cause.kind) {
    case "manual": {
      return "started by hand";
    }
    case "invocation": {
      return "started by another Automation";
    }
    default: {
      break;
    }
  }
  if (usual === undefined || startSignature(cause) === usual) {
    return undefined;
  }
  switch (cause.kind) {
    case "schedule": {
      return "started on schedule";
    }
    case "held_state": {
      return "started after a held State";
    }
    case "held_availability": {
      return "started after a held availability";
    }
    case "held_baseline": {
      return "started after a held Baseline";
    }
    case "device_fact": {
      return `started by ${entityLabel(cause.fact.entity_id) ?? "a device report"}`;
    }
    default: {
      return assertNever(cause);
    }
  }
};

const noLabel = (_id: string): string | undefined => undefined;

/** A history summary's row words; `usual` is the start not worth saying. */
export const historyRowWords = (
  summary: AutomationHistorySummary,
  {
    usual,
    entityLabel = noLabel,
  }: {
    usual?: string;
    entityLabel?: (id: string) => string | undefined;
  } = {}
): HistoryRowWords => {
  const notes = [
    startNote(summary.cause, usual, entityLabel),
    summary.condition_mode === "bypassed" ? "check bypassed" : undefined,
  ].filter((note): note is string => note !== undefined);
  const note = notes.length > 0 ? notes.join(", ") : undefined;
  const base = note ? { note } : {};
  if (summary.kind === "run") {
    const known = runOutcomes[summary.status];
    if (!known) {
      return {
        ...base,
        tone: "warn",
        outcome: "Ended",
        code: summary.status,
        pending: false,
        ordinary: false,
        problem: true,
      };
    }
    return {
      ...base,
      ...known,
      pending: summary.status === "running",
      ordinary: summary.status === "succeeded" && note === undefined,
      problem: summary.status === "failed" || summary.status === "interrupted",
    };
  }
  if (!skipReasons.has(summary.reason)) {
    return {
      ...base,
      tone: "warn",
      outcome: "Didn't run",
      code: summary.reason,
      pending: false,
      ordinary: false,
      problem: true,
    };
  }
  // An Only if "no" is the Automation working as designed; the others are not.
  const designed = summary.reason === "conditions_false";
  return {
    ...base,
    tone: designed ? "neutral" : "warn",
    outcome: skipOutcome(summary.reason),
    pending: false,
    ordinary: false,
    problem: !designed,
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
 * the rest into one line. Four rows is about 180px, the most a calm stretch
 * should take in a 900px column; a daily Automation never reaches it, and a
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
 * newest. Problems and entries with a note always stay visible; the list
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
