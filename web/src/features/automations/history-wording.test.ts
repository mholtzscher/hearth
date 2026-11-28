import { describe, expect, it } from "vitest";

import {
  goodnightWeek,
  porchNights,
} from "../../../.storybook/automation-history-fixtures";
import type {
  AutomationAdmissionCause,
  AutomationHistorySummary,
} from "../../api/types";
import {
  collapseOrdinary,
  historyDays,
  historyRowWords,
  ordinaryRunLimit,
  spanText,
  startSignature,
  usualStart,
} from "./history-wording";
import { clockTime } from "./plain-run-wording";

const schedule: AutomationAdmissionCause = { kind: "schedule" };
const button: AutomationAdmissionCause = {
  kind: "device_fact",
  fact: {
    fact_id: "fct_1",
    entity_id: "ent_button",
    emitted_at: "2026-11-05T21:48:12Z",
    family: "entity_event",
    event_id: "evt_1",
    name: "single_press",
  },
};
const base = {
  id: "arn_1",
  automation_id: "aut_1",
  automation_name: "Goodnight",
  revision: 1,
  cause: schedule,
  recorded_at: "2026-11-08T22:30:00Z",
  condition_mode: "not_configured",
  bypass_requested: false,
} as const;
const run = (
  status: string,
  extra: Partial<AutomationHistorySummary> = {}
): AutomationHistorySummary =>
  ({ ...base, kind: "run", status, ...extra }) as AutomationHistorySummary;
const skip = (reason: string): AutomationHistorySummary =>
  ({ ...base, kind: "skip", reason }) as AutomationHistorySummary;
/** What a row shows: tone, outcome, code and note, and its two flags. */
const say = (
  summary: AutomationHistorySummary,
  options?: Parameters<typeof historyRowWords>[1]
) => {
  const words = historyRowWords(summary, options);
  return [
    words.tone,
    [words.outcome, words.code, words.note].filter(Boolean).join(" | "),
    words.ordinary ? "ordinary" : "",
    words.problem ? "problem" : "",
  ];
};

/** A local instant on a November 2026 day. */
const local = (day: number, hour: number) =>
  new Date(2026, 10, day, hour).toISOString();
/** Entries by kind letter: o ordinary, anything else not. */
const items = (pattern: string) =>
  [...pattern].map((kind, index) => ({ id: `e${index}`, kind }));

/** A day's lines as kinds, with "+n" for a collapsed run. */
const shape = (pattern: string) =>
  collapseOrdinary(items(pattern), (item) => item.kind === "o").map((line) =>
    line.type === "row" ? line.item.kind : `+${line.items.length}`
  );

describe(historyRowWords, () => {
  it.each([
    ["a success", run("succeeded"), ["neutral", "Worked", "ordinary", ""]],
    ["a failure", run("failed"), ["error", "Failed", "", "problem"]],
    ["a stop", run("interrupted"), ["warn", "Stopped", "", "problem"]],
    ["a running Run", run("running"), ["info", "Running", "", ""]],
    [
      "an Only if no, which is the Automation working",
      skip("conditions_false"),
      ["neutral", "Didn't run: the Only if check said no", "", ""],
    ],
    [
      "a check that couldn't answer",
      skip("conditions_unknown"),
      [
        "warn",
        "Didn't run: the Only if check couldn't be answered",
        "",
        "problem",
      ],
    ],
    [
      "a Skip while busy",
      skip("automation_busy"),
      ["warn", "Didn't run: it was already running", "", "problem"],
    ],
    [
      "a late report",
      skip("stale_fact"),
      [
        "warn",
        "Didn't run: the report that matched came too late",
        "",
        "problem",
      ],
    ],
    [
      "an unknown status, by its code",
      run("paused"),
      ["warn", "Ended | paused", "", "problem"],
    ],
    [
      "an unknown reason, by its code",
      skip("quota_exceeded"),
      ["warn", "Didn't run | quota_exceeded", "", "problem"],
    ],
  ])("words %s", (_, summary, expected) => {
    expect(say(summary)).toStrictEqual(expected);
  });

  it.each([
    [
      "a manual start, with its bypassed check",
      run("succeeded", {
        cause: { kind: "manual" },
        condition_mode: "bypassed",
        bypass_requested: true,
      } as Partial<AutomationHistorySummary>),
      "Worked | started by hand, check bypassed",
    ],
    [
      "a start by another Automation",
      run("succeeded", {
        cause: {
          kind: "invocation",
          parent_automation_id: "aut_2",
          parent_run_id: "arn_2",
          parent_step_id: "s",
        },
      }),
      "Worked | started by another Automation",
    ],
    [
      "an unusual device start, by its Entity",
      run("succeeded", { cause: button }),
      "Worked | started by Button (Bedside button)",
    ],
    ["the usual schedule start, unsaid", run("succeeded"), "Worked"],
  ])("notes %s", (_, summary, expected) => {
    expect(
      say(summary, {
        usual: "schedule",
        entityLabel: (id) =>
          id === "ent_button" ? "Button (Bedside button)" : undefined,
      })[1]
    ).toBe(expected);
  });

  it("says a device report without a name it does not know", () => {
    expect(
      say(run("succeeded", { cause: button }), { usual: "schedule" })[1]
    ).toBe("Worked | started by a device report");
  });

  it("keeps a noted success out of a collapsed run", () => {
    expect(
      historyRowWords(run("succeeded", { cause: { kind: "manual" } })).ordinary
    ).toBeFalsy();
  });
});

describe(usualStart, () => {
  it("is the start most Trigger-begun entries share", () => {
    expect(usualStart(goodnightWeek)).toBe("schedule");
    expect(usualStart(porchNights)).toBe(
      startSignature(porchNights[0]?.cause ?? schedule)
    );
  });

  it("ignores manual and parent starts", () => {
    expect(
      usualStart([run("succeeded", { cause: { kind: "manual" } })])
    ).toBeUndefined();
  });
});

describe(historyDays, () => {
  const now = new Date(2026, 10, 9, 4);

  it("heads each local day: Today, Yesterday, then the day", () => {
    const days = historyDays(
      [
        { recorded_at: local(9, 3) },
        { recorded_at: local(8, 23) },
        { recorded_at: local(8, 1) },
        { recorded_at: local(4, 22) },
        { recorded_at: "not a time" },
      ],
      now
    );
    expect(days.map((day) => [day.label, day.items.length])).toStrictEqual([
      ["Today", 1],
      ["Yesterday", 2],
      [
        new Date(2026, 10, 4).toLocaleDateString(undefined, {
          weekday: "short",
          month: "short",
          day: "numeric",
        }),
        1,
      ],
      ["Earlier", 1],
    ]);
  });

  it("adds the year for another year", () => {
    const [day] = historyDays([{ recorded_at: local(-400, 12) }], now);
    expect(day?.label).toMatch(/\d{4}/u);
  });
});

describe(collapseOrdinary, () => {
  it("leaves a run up to the limit alone", () => {
    expect(shape("o".repeat(ordinaryRunLimit))).toStrictEqual(
      Array.from({ length: ordinaryRunLimit }, () => "o")
    );
  });

  it("shows the newest of a longer run and folds the rest", () => {
    expect(shape("oooooo")).toStrictEqual(["o", "+5"]);
  });

  it("never folds a problem or a noted entry, and splits runs around them", () => {
    expect(shape("ooooofoooon")).toStrictEqual([
      "o",
      "+4",
      "f",
      "o",
      "+3",
      "n",
    ]);
  });
});

describe(spanText, () => {
  it("runs from the oldest to the newest", () => {
    const newest = "2026-11-08T23:40:00Z";
    const oldest = "2026-11-08T18:04:00Z";
    expect(spanText([{ recorded_at: newest }, { recorded_at: oldest }])).toBe(
      `${clockTime(oldest)} – ${clockTime(newest)}`
    );
  });
});
