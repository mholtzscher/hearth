import type { AutomationHistorySummary } from "../../api/types";

/**
 * Whether any loaded entry is a Run still running. A Skip recorded while a
 * Run executes (`automation_busy`) lists above that Run, so the newest entry
 * alone does not say.
 */
export const anyRunning = (
  summaries: readonly AutomationHistorySummary[]
): boolean =>
  summaries.some(
    (summary) => summary.kind === "run" && summary.status === "running"
  );

/**
 * Loaded history, newest first: the latest first-page read, rows earlier
 * first-page reads showed, and earlier pages. A row once shown stays, even
 * when newer entries push it out of the reread first page; the latest read of
 * a row replaces its older copies, so a status change shows. Rows are ordered
 * by `recorded_at` as Core orders them, ties keeping the order read.
 */
export const mergeHistoryRows = (
  latest: readonly AutomationHistorySummary[],
  retained: readonly AutomationHistorySummary[],
  earlier: readonly AutomationHistorySummary[]
): AutomationHistorySummary[] => {
  const seen = new Set<string>();
  const rows = [...latest, ...retained, ...earlier].filter((row) => {
    if (seen.has(row.id)) {
      return false;
    }
    seen.add(row.id);
    return true;
  });
  return rows.toSorted(
    (a, b) => Date.parse(b.recorded_at) - Date.parse(a.recorded_at)
  );
};
