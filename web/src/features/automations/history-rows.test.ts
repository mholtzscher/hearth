// @vitest-environment node
import { describe, expect, it } from "vitest";

import type { AutomationHistorySummary } from "../../api/types";
import { historyRecheck, mergeHistoryRows } from "./history-rows";

const base = Date.parse("2026-11-08T23:00:00Z");

/** Entry `n` was recorded `n` minutes before `base`: 0 is the newest. */
const run = (
  n: number,
  status: "running" | "succeeded" = "succeeded"
): AutomationHistorySummary => ({
  id: `arn_${n}`,
  automation_id: "aut_1",
  automation_name: "Porch",
  revision: 1,
  cause: { kind: "schedule" },
  recorded_at: new Date(base - n * 60_000).toISOString(),
  condition_mode: "not_configured",
  bypass_requested: false,
  kind: "run",
  status,
});
const busySkip = (n: number): AutomationHistorySummary => ({
  ...run(n),
  id: `ask_${n}`,
  kind: "skip",
  reason: "automation_busy",
});

describe(mergeHistoryRows, () => {
  it("keeps every row shown when a reread first page drops its last one", () => {
    // The first page read 50 rows (1–50), one of them running; Load earlier
    // read the next 50 (51–100).
    const firstRead = Array.from({ length: 50 }, (_, n) =>
      run(n + 1, n === 0 ? "running" : "succeeded")
    );
    const earlier = Array.from({ length: 50 }, (_, n) => run(n + 51));
    const retained = mergeHistoryRows(firstRead, earlier);
    // A new entry arrived and the running Run finished: the reread holds the
    // new entry and the first 49, so row 50 is no longer on it.
    const reread = [
      run(0),
      ...firstRead.slice(0, 49).map((row) => ({ ...row })),
    ];
    reread[1] = run(1);

    const rows = mergeHistoryRows(reread, retained);

    expect(rows.map((row) => row.id)).toStrictEqual(
      Array.from({ length: 101 }, (_, n) => `arn_${n}`)
    );
    expect(rows[1]).toMatchObject({ id: "arn_1", status: "succeeded" });
  });

  it("keeps the last polled status when a displaced row overlaps an older page", () => {
    const retained = mergeHistoryRows([run(0)], [run(1)]);
    const older = [run(1, "running"), run(2)];
    expect(mergeHistoryRows(retained, older)).toStrictEqual([
      run(0),
      run(1),
      run(2),
    ]);
  });

  it("orders by when each entry was recorded, ties as read", () => {
    const tie = { ...run(2), id: "arn_tie" };
    expect(
      mergeHistoryRows([run(3), tie], [run(2), run(1)]).map((row) => row.id)
    ).toStrictEqual(["arn_1", "arn_tie", "arn_2", "arn_3"]);
  });
});

describe(historyRecheck, () => {
  it("bridges a disjoint first page only as far as the newest retained ID", () => {
    const first = { items: [run(2)], next_cursor: "a" };
    const next = { items: [run(0)], next_cursor: "new" };
    expect(historyRecheck("all", [run(2), run(3)], first, next)).toBe("arn_2");
  });

  it("keeps an older running row without rereading it on an unchanged poll", () => {
    const first = {
      items: [busySkip(0)],
      counts: { all: 2, problems: 1, running: 1, completed: 0, skipped: 1 },
      next_cursor: "a",
    };
    expect(
      historyRecheck("all", [busySkip(0), run(1, "running")], first, first)
    ).toBeUndefined();
  });

  it("avoids rechecking older pages when all new matches are on page one", () => {
    const first = {
      items: [busySkip(1)],
      counts: { all: 3, problems: 2, running: 1, completed: 0, skipped: 2 },
      next_cursor: "a",
    };
    const next = {
      items: [busySkip(0), busySkip(1)],
      counts: { all: 4, problems: 3, running: 1, completed: 0, skipped: 3 },
      next_cursor: "a",
    };
    expect(
      historyRecheck("problems", [busySkip(1), busySkip(2)], first, next)
    ).toBeUndefined();
  });
});
