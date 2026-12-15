import type {
  ActivityEvidence,
  ActivityFilter,
  ActivityPage,
  AutomationHistoryEntry,
  AutomationHistorySummary,
  AutomationRun,
} from "../src/api/types";

type Summary = AutomationHistorySummary;

const matches: Record<ActivityFilter, (item: Summary) => boolean> = {
  all: () => true,
  problems: (item) =>
    item.kind === "run"
      ? item.status === "failed" || item.status === "interrupted"
      : item.reason === "automation_busy" ||
        item.reason === "stale_fact" ||
        item.reason === "conditions_unknown",
  completed: (item) => item.kind === "run" && item.status === "succeeded",
  skipped: (item) => item.kind === "skip",
  running: (item) => item.kind === "run" && item.status === "running",
};

export const isActivityFilter = (value: string): value is ActivityFilter =>
  Object.hasOwn(matches, value);

const contextOf = (run: AutomationRun): ActivityEvidence["context"] => {
  if (
    run.status === "interrupted" &&
    (run.failure_code === "core_stopping" ||
      run.failure_code === "core_restarted" ||
      run.failure_code === "executor_fault")
  ) {
    return run.failure_code;
  }
  if (
    run.status === "failed" &&
    run.executions.some(
      (step) => step.kind === "command" && step.phase === "failed"
    )
  ) {
    return "command_failed";
  }
  if (
    run.status === "running" &&
    run.executions.some(
      (step) => step.kind === "delay" && step.phase === "running"
    )
  ) {
    return "waiting";
  }
};

const withEvidence = (
  item: Summary,
  entry: AutomationHistoryEntry | undefined
): Summary => {
  if (
    item.kind !== "run" ||
    entry?.kind !== "run" ||
    item.status !== entry.run.status
  ) {
    return item;
  }
  const { run } = entry;
  return {
    ...item,
    started_at: run.started_at,
    ...(run.status === "running" ? {} : { completed_at: run.completed_at }),
    context: contextOf(run),
  };
};

export const plainSummary = (item: Summary): Summary => {
  if (item.kind === "skip") {
    return item;
  }
  const {
    started_at: _started,
    completed_at: _completed,
    context: _context,
    ...plain
  } = item;
  return plain;
};

/** The last returned ID locates the exclusive boundary in this household. */
export const activityPage = (
  history: Summary[],
  entries: ReadonlyMap<string, AutomationHistoryEntry>,
  filter: ActivityFilter,
  limit: number,
  cursor: string | null
): ActivityPage | undefined => {
  const sorted = history.toSorted(
    (a, b) =>
      Date.parse(b.recorded_at) - Date.parse(a.recorded_at) ||
      b.id.localeCompare(a.id)
  );
  const start = cursor ? sorted.findIndex((item) => item.id === cursor) + 1 : 0;
  if (cursor && !start) {
    return;
  }
  const rows = sorted.slice(start).filter(matches[filter]);
  const items = rows
    .slice(0, limit)
    .map((item) => withEvidence(item, entries.get(item.id)));
  const page: ActivityPage = { items };
  if (rows.length > limit) {
    page.next_cursor = items.at(-1)?.id;
  }
  if (!cursor) {
    page.counts = {
      all: history.length,
      problems: history.filter(matches.problems).length,
      completed: history.filter(matches.completed).length,
      skipped: history.filter(matches.skipped).length,
      running: history.filter(matches.running).length,
    };
  }
  return page;
};
