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
    ["a success", run("succeeded"), ["neutral", "Ran", "ordinary", ""]],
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
      "Ran | started by hand, check bypassed",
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
      "Ran | started by another Automation",
    ],
    [
      "an unusual device start, by its Entity",
      run("succeeded", { cause: button }),
      "Ran | started by Button (Bedside button)",
    ],
    [
      "an unusual held availability",
      run("succeeded", {
        cause: {
          kind: "held_availability",
          evidence: {
            trigger_id: "air-offline",
            started_at: "2026-11-08T21:00:00Z",
            due_at: "2026-11-08T22:00:00Z",
            status: "unavailable",
            reason_code: "device_unreachable",
          },
        },
      }),
      "Ran | started after a held availability",
    ],
    [
      "an unusual held Baseline",
      run("succeeded", {
        cause: {
          kind: "held_baseline",
          evidence: {
            trigger_id: "co2-unusual",
            started_at: "2026-11-08T21:00:00Z",
            due_at: "2026-11-08T21:30:00Z",
            value: 2104,
            threshold: 1561,
            baseline: {
              hour_start: "2026-11-08T21:00:00Z",
              center: 1198,
              spread: 104,
              samples: 12,
              from: "2026-10-28T21:00:00Z",
            },
          },
        },
      }),
      "Ran | started after a held Baseline",
    ],
    ["the usual schedule start, unsaid", run("succeeded"), "Ran"],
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
    ).toBe("Ran | started by a device report");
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
  const zone = "America/New_York";
  // 5:00 AM on Monday, Nov 9 in New York.
  const now = new Date("2026-11-09T10:00:00Z");
  const labels = (
    entries: { recorded_at: string }[],
    at = now,
    inZone = zone
  ) =>
    historyDays(entries, at, inZone).map((day) => [
      day.label,
      day.items.length,
    ]);

  it("heads each household day: Today, Yesterday, then the day", () => {
    expect(
      labels([
        { recorded_at: "2026-11-09T08:00:00Z" },
        { recorded_at: "2026-11-09T04:30:00Z" },
        { recorded_at: "2026-11-08T06:00:00Z" },
        { recorded_at: "2026-11-05T03:00:00Z" },
        { recorded_at: "not a time" },
      ])
    ).toStrictEqual([
      ["Today", 1],
      ["Yesterday", 2],
      ["Wed, Nov 4", 1],
      ["Earlier", 1],
    ]);
  });

  it("keeps an 11:30 PM Run on its household day when UTC is a day ahead", () => {
    const late = [{ recorded_at: "2026-11-09T04:30:00Z" }];
    expect(labels(late)).toStrictEqual([["Yesterday", 1]]);
    expect(labels(late, now, "UTC")).toStrictEqual([["Today", 1]]);
  });

  it("rolls Today at household midnight", () => {
    const evening = [{ recorded_at: "2026-11-09T01:00:00Z" }];
    // 11:59 PM and 12:01 AM in New York.
    expect(labels(evening, new Date("2026-11-09T04:59:00Z"))).toStrictEqual([
      ["Today", 1],
    ]);
    expect(labels(evening, new Date("2026-11-09T05:01:00Z"))).toStrictEqual([
      ["Yesterday", 1],
    ]);
  });

  it("groups by household day across a daylight-saving change", () => {
    // 10:30 PM on Oct 31 (EDT) and Nov 1 (EST) are 25 hours apart.
    expect(
      labels(
        [
          { recorded_at: "2026-11-02T03:30:00Z" },
          { recorded_at: "2026-11-01T02:30:00Z" },
        ],
        new Date("2026-11-02T12:00:00Z")
      )
    ).toStrictEqual([
      ["Yesterday", 1],
      ["Sat, Oct 31", 1],
    ]);
  });

  it("adds the year for another year", () => {
    const [day] = historyDays(
      [{ recorded_at: "2025-06-01T16:00:00Z" }],
      now,
      zone
    );
    expect(day?.label).toMatch(/2025/u);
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
    expect(
      spanText(
        [{ recorded_at: newest }, { recorded_at: oldest }],
        "America/New_York"
      )
    ).toMatch(/^1:04\sPM – 6:40\sPM$/u);
  });
});
