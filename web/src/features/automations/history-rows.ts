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
 * The first list wins duplicate IDs and comes first for tied timestamps.
 * Polls take precedence over retained rows, which take precedence over older pages.
 */
export const mergeHistoryRows = (
  preferred: readonly AutomationHistorySummary[],
  fallback: readonly AutomationHistorySummary[]
): AutomationHistorySummary[] => {
  const seen = new Set<string>();
  const rows = [...preferred, ...fallback].filter((row) => {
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
