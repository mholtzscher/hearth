// @vitest-environment node
import { describe, expect, it } from "vitest";

import type { AutomationHistorySummary } from "../../api/types";
import { activityContext, activityDuration } from "./activity-wording";

const started = "2026-11-08T22:30:00Z";
const now = Date.parse("2026-11-08T22:32:04Z");
const run = {
  kind: "run",
  status: "succeeded",
  started_at: started,
  recorded_at: started,
  id: "arn_1",
  automation_id: "aut_1",
  automation_name: "Goodnight",
  revision: 1,
  cause: { kind: "schedule" },
  condition_mode: "not_configured",
  bypass_requested: false,
} as const satisfies AutomationHistorySummary;

describe(activityDuration, () => {
  it.each([
    [started, "<1s"],
    ["2026-11-08T22:30:00.999Z", "<1s"],
    ["2026-11-08T22:30:12Z", "12s"],
    ["2026-11-08T22:32:04Z", "2m 4s"],
    ["2026-11-08T22:29:59Z", undefined],
    ["invalid", undefined],
  ])("reports a terminal interval ending at %s", (completed_at, expected) => {
    expect(activityDuration({ ...run, completed_at }, now)).toBe(expected);
  });

  it("uses the clock only while running, never substituting admission for a missing start", () => {
    expect(activityDuration(run, now)).toBeUndefined();
    expect(activityDuration({ ...run, status: "running" }, now)).toBe("2m 4s");
    const { started_at: _start, ...missing } = run;
    expect(
      activityDuration({ ...missing, status: "running" }, now)
    ).toBeUndefined();
    expect(
      activityDuration({ ...run, kind: "skip", reason: "automation_busy" }, now)
    ).toBeUndefined();
  });
});

describe(activityContext, () => {
  it("labels a completed sequence", () => {
    expect(
      activityContext({
        ...run,
        cause: { kind: "sequence" },
      })
    ).toBe("Sequence completed");
  });

  it("explains a stop only with recorded evidence", () => {
    const stopped = { ...run, status: "interrupted" } as const;
    expect(activityContext(stopped)).toBe("Schedule");
    expect(activityContext({ ...stopped, context: "core_restarted" })).toBe(
      "Hearth restarted"
    );
    expect(activityContext({ ...stopped, context: "core_stopping" })).toBe(
      "Hearth was shutting down"
    );
    expect(activityContext({ ...stopped, context: "executor_fault" })).toBe(
      "Hearth hit an internal fault"
    );
  });

  it("names a failed Command or active wait", () => {
    expect(
      activityContext({ ...run, status: "failed", context: "command_failed" })
    ).toBe("Command failed");
    expect(
      activityContext({ ...run, status: "running", context: "waiting" })
    ).toBe("Waiting");
  });
});
