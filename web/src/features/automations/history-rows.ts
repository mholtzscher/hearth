import type {
  ActivityFilter,
  ActivityPage,
  AutomationHistorySummary,
} from "../../api/types";

const isRunning = (row: AutomationHistorySummary) =>
  row.kind === "run" && row.status === "running";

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

// The retained keyset is contiguous. Walk a disjoint refresh to its first
// overlap, or farther if an older Run may have changed inside that range.
export const historyRecheck = (
  filter: ActivityFilter,
  rows: readonly AutomationHistorySummary[],
  previous: ActivityPage,
  next: ActivityPage
): string | undefined => {
  const end = rows.at(-1);
  if (!next.next_cursor || !end) {
    return;
  }
  const latest = new Set(next.items.map((row) => row.id));
  const retained = new Set(rows.map((row) => row.id));
  const arrivals = next.items.filter((row) => !retained.has(row.id)).length;
  if (filter === "problems" || filter === "completed") {
    // A newly terminal Run can enter below page one at its admission time.
    const growth =
      (next.counts?.[filter] ?? 0) - (previous.counts?.[filter] ?? 0);
    if (growth > arrivals && !latest.has(end.id)) {
      return end.id;
    }
  }
  if (filter === "all") {
    const running = rows.find(isRunning);
    if (
      running &&
      !latest.has(running.id) &&
      (previous.items.some(isRunning) ||
        !next.counts?.running ||
        next.items.some(isRunning))
    ) {
      return running.id;
    }
  }
  return arrivals === next.items.length ? rows[0].id : undefined;
};
