// @vitest-environment node
import { describe, expect, it } from "vitest";

import type { AutomationHistorySummary } from "../../api/types";
import { anyRunning, mergeHistoryRows } from "./history-rows";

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

describe(anyRunning, () => {
  it("keeps polling while a Run under a newer busy Skip still runs", () => {
    expect(anyRunning([busySkip(0), run(1, "running")])).toBeTruthy();
  });

  it("stops once no loaded Run is running", () => {
    expect(anyRunning([busySkip(0), run(1)])).toBeFalsy();
  });
});

describe(mergeHistoryRows, () => {
  it("keeps every row shown when a reread first page drops its last one", () => {
    // The first page read 50 rows (1–50), one of them running; Load earlier
    // read the next 50 (51–100).
    const firstRead = Array.from({ length: 50 }, (_, n) =>
      run(n + 1, n === 4 ? "running" : "succeeded")
    );
    const earlier = Array.from({ length: 50 }, (_, n) => run(n + 51));
    const retained = mergeHistoryRows(firstRead, earlier);
    // A new entry arrived and the running Run finished: the reread holds the
    // new entry and the first 49, so row 50 is no longer on it.
    const reread = [
      run(0),
      ...firstRead.slice(0, 49).map((row) => ({ ...row })),
    ];
    reread[5] = run(5);

    const rows = mergeHistoryRows(reread, retained);

    expect(rows.map((row) => row.id)).toStrictEqual(
      Array.from({ length: 101 }, (_, n) => `arn_${n}`)
    );
    expect(rows[5]).toMatchObject({ id: "arn_5", status: "succeeded" });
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
