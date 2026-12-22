// @vitest-environment node
import { describe, expect, it } from "vitest";

import type {
  AutomationBranchCondition,
  AutomationComparison,
  AutomationStep,
  AutomationTrigger,
  Entity,
  Quantity,
} from "../../api/types";
import { phraseText } from "./plain-run-wording";
import {
  describeCondition,
  describeTrigger,
  plainCondition,
  plainSchedule,
  plainStep,
  plainTrigger,
  sentence,
} from "./plain-wording";
import type { Phrase, PlainFacts } from "./plain-wording";

const quantity = (unit: string, label = unit): Quantity => ({
  unit,
  label,
  fraction_digits: 0,
});
const entity = (
  id: string,
  type: string,
  name: string,
  options: {
    quantities?: Record<string, Quantity>;
    support?: Record<string, unknown>;
  } = {}
): Entity => ({
  id,
  device_id: "dev_test",
  adapter_id: "adapter_test",
  adapter_name: name,
  name_override: null,
  name,
  type: `hearth.${type}/v1`,
  enabled: true,
  availability: {
    status: "available",
    source: "adapter",
    since: "2026-11-09T10:00:00Z",
    evidence_at: "2026-11-09T10:00:00Z",
  },
  support: { state: options.support ?? {}, operations: {} },
  quantities: options.quantities,
  state: null,
});
const entities = [
  entity("motion", "binarysensor", "Motion"),
  entity("lamp", "power", "Lamp"),
  entity("lock", "lock", "Lock"),
  entity("button", "enumevent", "Button"),
  entity("lux", "numericsensor", "Illuminance", {
    support: { unit: "lx" },
    quantities: { "": quantity("lx") },
  }),
  entity("outside", "temperature", "Outdoor temperature", {
    quantities: { "": quantity("Cel", "°C") },
  }),
  entity("us-outside", "temperature", "Porch temperature", {
    quantities: { "": quantity("[degF]", "°F") },
  }),
  entity("dim", "brightness", "Lamp brightness", {
    quantities: { "": quantity("%") },
  }),
  entity("garage", "cover", "Garage door", {
    quantities: { "/position": quantity("%") },
  }),
  entity("thermostat", "thermostat", "Thermostat", {
    quantities: {
      "/target_temperature": quantity("Cel", "°C"),
      "/target_temperature_low": quantity("Cel", "°C"),
      "/target_temperature_high": quantity("Cel", "°C"),
    },
  }),
  entity("us-thermostat", "thermostat", "Upstairs thermostat", {
    quantities: {
      "/target_temperature_low": quantity("[degF]", "°F"),
      "/target_temperature_high": quantity("[degF]", "°F"),
    },
  }),
  entity("speaker", "mediaplayer", "Speaker"),
];
const facts: PlainFacts = {
  entity: (id) => entities.find((item) => item.id === id),
  destinationName: (id) => (id === "ndst_household" ? "Household" : undefined),
};

/** A phrase as a reader sees it: names for Entities, marked exact and code parts. */
const text = (phrase: Phrase | undefined): string | undefined =>
  // No-break spaces keep units with their numbers; compare them as spaces.
  phrase
    ?.map((part) => {
      if (typeof part === "string") {
        return part;
      }
      if ("keyword" in part) {
        return part.keyword;
      }
      if ("entity" in part) {
        return facts.entity(part.entity)?.name ?? part.entity;
      }
      if ("automation" in part) {
        return `[automation ${part.automation}]`;
      }
      if ("history" in part) {
        return `[${part.history.text}]`;
      }
      if ("quote" in part) {
        return `“${part.quote}”`;
      }
      if ("expression" in part) {
        return `\`${part.expression}\``;
      }
      if ("exactCondition" in part) {
        return `[exact ${part.exactCondition.id}]`;
      }
      return `[exact trigger ${part.exactTrigger.id}]`;
    })
    .join("")
    .replaceAll("\u00A0", " ");

const sayStep = (step: AutomationStep) => {
  const wording = plainStep(facts, step);
  return wording && [text(wording.phrase), text(wording.detail)];
};

const compare = (
  operator: AutomationComparison["operator"],
  operand: unknown,
  value_pointer = ""
): AutomationComparison => ({ value_pointer, operator, operand });
const state = (
  entity_id: string,
  comparison: AutomationComparison,
  extra: { id?: string; max_age_seconds?: number } = {}
): AutomationBranchCondition => ({
  id: extra.id ?? entity_id,
  kind: "entity_state",
  entity_id,
  ...comparison,
  ...(extra.max_age_seconds === undefined
    ? {}
    : { max_age_seconds: extra.max_age_seconds }),
});
const observation = (
  entity_id: string,
  comparisons: AutomationComparison[],
  options: {
    previous?: AutomationComparison[];
    dispositions?: ("applied" | "unchanged")[];
  } = {}
): AutomationTrigger => ({
  id: "observed",
  kind: "observation",
  entity_id,
  dispositions: options.dispositions ?? ["applied"],
  comparisons,
  ...(options.previous ? { previous_comparisons: options.previous } : {}),
});
const command = (
  entity_id: string,
  operation: string,
  parameters: Record<string, unknown>
): AutomationStep => ({
  id: "act",
  kind: "command",
  entity_id,
  operation,
  parameters,
});

describe(plainSchedule, () => {
  it.each([
    ["30 22 * * *", "every day at 10:30 PM"],
    ["0 7 * * 1-5", "every weekday at 7:00 AM"],
    ["0 7 * * MON-FRI", "every weekday at 7:00 AM"],
    ["0 9 * * 0,6", "on weekends at 9:00 AM"],
    ["0 9 * * SAT,SUN", "on weekends at 9:00 AM"],
    ["15 6 * * MON,THU", "on Mondays and Thursdays at 6:15 AM"],
    ["0 8 * * 1,3,5", "on Mondays, Wednesdays and Fridays at 8:00 AM"],
    ["0 7,19 * * *", "every day at 7:00 AM and 7:00 PM"],
    ["*/15 * * * *", "every 15 minutes"],
    ["*/15 * * * 1-5", "every 15 minutes on weekdays"],
    ["* * * * *", "every minute"],
    ["0 * * * *", "every hour on the hour"],
    ["5 * * * 6", "every hour at 5 minutes past on Saturdays"],
  ])("says %s as %s", (expression, expected) => {
    expect(plainSchedule(expression)).toBe(expected);
  });

  it.each([
    ["*/7 * * * *", "a step that does not divide the hour"],
    ["0 */2 * * *", "an hour step"],
    ["0 9 1 * *", "a day of the month"],
    ["0 9 * * 1/2", "a weekday step"],
    ["0 9 * *", "too few fields"],
  ])("leaves %s exact (%s)", (expression) => {
    expect(plainSchedule(expression)).toBeUndefined();
  });
});

const renderedText = (phrase: Phrase) =>
  phraseText(
    phrase,
    (id) => facts.entity(id)?.name,
    () => {}
  );

const keywords = (phrase: Phrase) =>
  phrase.filter((part) => typeof part !== "string" && "keyword" in part);

describe(plainTrigger, () => {
  it("orders sequence predicates and anchors the window to confirmation", () => {
    const stage = {
      entity_id: "outside",
      for_seconds: 60,
    };
    const phrase = plainTrigger(facts, {
      kind: "sequence",
      id: "temperature",
      stages: [
        { ...stage, comparisons: [compare("gt", 20_000)] },
        { ...stage, comparisons: [compare("lt", 15_000)] },
      ],
      within_seconds: 3600,
    });
    expect(renderedText(phrase ?? [])).toBe(
      "Outdoor temperature has been above 20 °C for 1 minute, then Outdoor temperature has been below 15 °C for 1 minute (finish within 1 hour after stage 1 is confirmed)"
    );
  });

  it("keeps and in observation prose as plain text", () => {
    const phrase =
      plainTrigger(facts, observation("lux", [compare("gt", 10)])) ?? [];
    expect(keywords(phrase)).toStrictEqual([]);
    expect(renderedText(phrase)).toBe("Illuminance changes and is above 10 lx");
  });

  it("keeps and in single-stage prose as plain text", () => {
    const phrase =
      plainTrigger(facts, {
        id: "held",
        kind: "sequence",
        stages: [
          {
            entity_id: "outside",
            comparisons: [compare("gt", 20_000), compare("lt", 30_000)],
            for_seconds: 3600,
          },
        ],
      }) ?? [];
    expect(keywords(phrase)).toStrictEqual([]);
    expect(renderedText(phrase)).toBe(
      "Outdoor temperature has been above 20 °C and below 30 °C for 1 hour"
    );
  });

  it("names catalogued readings even when both operands must stay exact", () => {
    const trigger = observation("garage", [compare("gt", 10, "/position")], {
      previous: [compare("eq", [1], "/missing_field")],
    });
    const summary = describeTrigger(facts, trigger, "inline");
    expect(summary && "entity" in summary && text(summary.detail)).toBe(
      "changes · position > `10` · previously Unavailable reading"
    );
  });

  it.each<[string, AutomationTrigger, string]>([
    [
      "a schedule",
      { id: "nightly", kind: "cron", expression: "30 22 * * *" },
      "every day at 10:30 PM",
    ],
    [
      "a binary sensor turning on",
      observation("motion", [compare("eq", true)]),
      "Motion turns on",
    ],
    [
      "a power Entity turning off",
      observation("lamp", [compare("eq", false)]),
      "Lamp turns off",
    ],
    [
      "a text State it becomes",
      observation("lock", [compare("eq", "jammed")]),
      "Lock becomes jammed",
    ],
    ["any change", observation("motion", []), "Motion changes"],
    [
      "repeated reports",
      observation("motion", [compare("eq", true)], {
        dispositions: ["applied", "unchanged"],
      }),
      "Motion reports on",
    ],
    [
      "a numeric change without a crossing",
      observation("lux", [compare("gt", 10)]),
      "Illuminance changes and is above 10 lx",
    ],
    [
      "an upward crossing",
      observation("lux", [compare("gt", 10)], {
        previous: [compare("lte", 10)],
      }),
      "Illuminance rises above 10 lx",
    ],
    [
      "a downward crossing in milli-Celsius",
      observation("outside", [compare("lt", 3000)], {
        previous: [compare("gte", 3000)],
      }),
      "Outdoor temperature drops below 3 °C",
    ],
    [
      "a pinned boolean transition",
      observation("motion", [compare("eq", true)], {
        previous: [compare("ne", true)],
      }),
      "Motion turns on",
    ],
    [
      "a change from the opposite boolean value",
      observation("motion", [compare("eq", false)], {
        previous: [compare("eq", true)],
      }),
      "Motion turns off",
    ],
    [
      "an Entity Event",
      {
        id: "bedside",
        kind: "entity_event",
        entity_id: "button",
        event_name: "single_press",
      },
      "Button sends “single press”",
    ],
    [
      "a held text State",
      {
        id: "held",
        kind: "sequence",
        stages: [
          {
            entity_id: "lock",
            comparisons: [compare("eq", "unlocked")],
            for_seconds: 300,
          },
        ],
      },
      "Lock has been unlocked for 5 minutes",
    ],
    [
      "a held numeric range",
      {
        id: "held",
        kind: "sequence",
        stages: [
          {
            entity_id: "outside",
            comparisons: [compare("gt", 20_000), compare("lt", 30_000)],
            for_seconds: 3600,
          },
        ],
      },
      "Outdoor temperature has been above 20 °C and below 30 °C for 1 hour",
    ],
  ])("says %s", (_, trigger, expected) => {
    expect(text(plainTrigger(facts, trigger))).toBe(expected);
  });

  it.each<[string, AutomationTrigger]>([
    [
      "an unrecognised schedule",
      { id: "odd", kind: "cron", expression: "*/7 * * * *" },
    ],
    [
      "unchanged reports only",
      observation("motion", [compare("eq", true)], {
        dispositions: ["unchanged"],
      }),
    ],
    [
      "a nested pointer, which another field's change can match",
      observation("garage", [compare("gt", 0, "/position")]),
    ],
    [
      "a previous comparison that is not a crossing",
      observation("lux", [compare("gt", 10)], {
        previous: [compare("lte", 5)],
      }),
    ],
    [
      "previous comparisons with unchanged reports",
      observation("lux", [compare("gt", 10)], {
        previous: [compare("lte", 10)],
        dispositions: ["applied", "unchanged"],
      }),
    ],
    [
      "the same boolean value before and after",
      observation("motion", [compare("eq", true)], {
        previous: [compare("eq", true)],
      }),
    ],
    ["a negated comparison", observation("lock", [compare("ne", "locked")])],
    [
      "a household unit that is not the canonical one",
      observation("us-outside", [compare("gt", 25_000)]),
    ],
    ["an Entity Hearth has not loaded", observation("unknown", [])],
    [
      "a negated hold",
      {
        id: "held",
        kind: "sequence",
        stages: [
          {
            entity_id: "lock",
            comparisons: [compare("ne", "locked")],
            for_seconds: 60,
          },
        ],
      },
    ],
  ])("leaves %s exact", (_, trigger) => {
    expect(plainTrigger(facts, trigger)).toBeUndefined();
  });
});

describe(plainCondition, () => {
  const triggers: AutomationTrigger[] = [
    {
      id: "bedside",
      kind: "entity_event",
      entity_id: "button",
      event_name: "single_press",
    },
    { id: "odd", kind: "cron", expression: "*/7 * * * *" },
    { id: "minute", kind: "cron", expression: "* * * * *" },
  ];
  const either: AutomationBranchCondition = {
    id: "started",
    kind: "trigger",
    trigger_ids: ["bedside", "minute"],
  };
  const say = (condition: AutomationBranchCondition) =>
    text(plainCondition(facts, condition, ["conditions"], triggers));

  it("lists every household constraint and both wraparounds", () => {
    expect(
      say({
        id: "winter",
        kind: "date_time",
        time: { start: "22:00", end: "02:00" },
        annual: { start: "12-01", end: "01-06" },
        date: { start: "2026-12-20", end: "2027-01-04" },
        weekdays: ["mon", "fri"],
        months: [12, 1],
      })
    ).toBe(
      "Household time: from 22:00 up to but excluding 02:00 (overnight); 2026-12-20 through 2027-01-04; Dec 1 through Jan 6 every year (across New Year); Mon, Fri; Dec, Jan"
    );
  });

  const alternatives = (...children: AutomationBranchCondition[]) =>
    plainCondition(facts, { id: "any", kind: "any", children }, [], triggers);

  it("uses or for two alternatives and plain semicolons for longer lists", () => {
    const lamp = state("lamp", compare("eq", true));
    const lock = state("lock", compare("eq", "locked"));
    const pair = alternatives(lamp, lock);
    expect(keywords(pair)).toStrictEqual([{ keyword: "or" }]);
    expect(renderedText(pair)).toBe("Lamp is on or Lock is locked");

    const list = alternatives(lamp, lock, state("lux", compare("lt", 10)));
    expect(keywords(list)).toStrictEqual([]);
    expect(list.filter((part) => part === "; ")).toHaveLength(2);
    expect(renderedText(list)).toBe(
      "any of these: Lamp is on; Lock is locked; Illuminance is below 10 lx"
    );
  });

  it("marks condition and comparison connectives as keywords", () => {
    const observed = observation(
      "lux",
      [compare("gte", 5), compare("lt", 10)],
      {
        previous: [compare("lt", 5)],
      }
    );
    const phrase = sentence(
      describeCondition(
        facts,
        {
          id: "both",
          kind: "all",
          children: [
            state("lamp", compare("eq", true)),
            {
              id: "source",
              kind: "trigger",
              trigger_ids: [observed.id, "minute"],
            },
          ],
        },
        [],
        [...triggers, observed],
        "inline"
      )
    );
    expect(keywords(phrase)).toStrictEqual([
      { keyword: "and" },
      { keyword: "started by" },
      { keyword: "and" },
      { keyword: "previously" },
      { keyword: "or" },
    ]);
  });

  it("keeps exact references at their original paths inside groups", () => {
    const unknown = state("missing", compare("eq", true));
    const group: AutomationBranchCondition = {
      id: "both",
      kind: "all",
      children: [
        { id: "negate", kind: "not", child: unknown },
        { id: "source", kind: "trigger", trigger_ids: ["odd"] },
      ],
    };
    const phrase = plainCondition(facts, group, ["conditions"], triggers);
    expect(phrase).toContainEqual({
      exactCondition: unknown,
      path: ["conditions", "children", 0, "child"],
    });
    expect(phrase).toContainEqual({
      exactTrigger: triggers[1],
      path: ["triggers", 1],
    });
  });

  it.each<[string, AutomationBranchCondition, string]>([
    ["power on", state("lamp", compare("eq", true)), "Lamp is on"],
    ["power off", state("lamp", compare("eq", false)), "Lamp is off"],
    ["not on", state("lamp", compare("ne", true)), "Lamp is not on"],
    ["a lock State", state("lock", compare("eq", "locked")), "Lock is locked"],
    [
      "a maximum age",
      state("lock", compare("ne", "locked"), { max_age_seconds: 30 }),
      "Lock is not locked (reading at most 30 seconds old)",
    ],
    [
      "a reading below a value",
      state("lux", compare("lt", 10)),
      "Illuminance is below 10 lx",
    ],
    [
      "a reading at least a value",
      state("lux", compare("gte", 5)),
      "Illuminance is at least 5 lx",
    ],
    [
      "milli-Celsius in Celsius",
      state("outside", compare("lt", 8000)),
      "Outdoor temperature is below 8 °C",
    ],
    [
      "an open cover",
      state("garage", compare("gt", 0, "/position")),
      "Garage door is open",
    ],
    [
      "a closed cover",
      state("garage", compare("eq", 0, "/position")),
      "Garage door is closed",
    ],
    [
      "a partly open cover",
      state("garage", compare("gt", 40, "/position")),
      "Garage door is more than 40 % open",
    ],
    [
      "a nested catalogued field, named",
      state("thermostat", compare("eq", "heat_cool", "/mode")),
      "Thermostat mode is heat & cool",
    ],
    [
      "two required Conditions",
      {
        id: "both",
        kind: "all",
        children: [
          state("lamp", compare("eq", true)),
          state("lock", compare("eq", "locked")),
        ],
      },
      "Lamp is on and Lock is locked",
    ],
    [
      "three required Conditions",
      {
        id: "every",
        kind: "all",
        children: [
          state("lamp", compare("eq", true)),
          state("lock", compare("eq", "locked")),
          state("lux", compare("lt", 10)),
        ],
      },
      "all of these: Lamp is on; Lock is locked; Illuminance is below 10 lx",
    ],
    [
      "alternatives with a nested group",
      {
        id: "either",
        kind: "any",
        children: [
          state("lamp", compare("eq", true)),
          {
            id: "both",
            kind: "all",
            children: [
              state("lock", compare("eq", "locked")),
              state("lux", compare("lt", 10)),
            ],
          },
        ],
      },
      "Lamp is on or (Lock is locked and Illuminance is below 10 lx)",
    ],
    [
      "none of several",
      {
        id: "none",
        kind: "not",
        child: {
          id: "any",
          kind: "any",
          children: [
            state("lamp", compare("eq", true)),
            state("lock", compare("eq", "locked")),
          ],
        },
      },
      "none of these: Lamp is on; Lock is locked",
    ],
    [
      "a negated State",
      { id: "not", kind: "not", child: state("lamp", compare("eq", true)) },
      "Lamp is not on",
    ],
    [
      "trigger alternatives under all",
      {
        id: "both",
        kind: "all",
        children: [state("lamp", compare("eq", true)), either],
      },
      "Lamp is on and (started by Button sends “single press” or every minute)",
    ],
    [
      "negated trigger alternatives",
      { id: "not", kind: "not", child: either },
      "not (started by Button sends “single press” or every minute)",
    ],
    [
      "the Trigger that started the Run",
      { id: "started", kind: "trigger", trigger_ids: ["bedside"] },
      "started by Button sends “single press”",
    ],
    [
      "an expression, shown as code",
      { id: "quiet", kind: "expression", expr: "vars.quiet" },
      "`vars.quiet`",
    ],
  ])("says %s", (_, condition, expected) => {
    expect(say(condition)).toBe(expected);
  });

  it.each<[string, AutomationBranchCondition, string]>([
    [
      "an Entity Hearth has not loaded",
      state("unknown", compare("eq", true), { id: "missing" }),
      "[exact missing]",
    ],
    [
      "an ordering comparison on a yes/no State",
      state("lamp", compare("lt", true), { id: "odd" }),
      "[exact odd]",
    ],
    [
      "a text value outside the type's choices",
      state("lock", compare("eq", "open"), { id: "odd" }),
      "[exact odd]",
    ],
    [
      "a nested pointer the type does not catalogue",
      state("lamp", compare("eq", true, "/battery"), { id: "odd" }),
      "[exact odd]",
    ],
    [
      "a household unit that is not the canonical one",
      state("us-outside", compare("lt", 8000), { id: "odd" }),
      "[exact odd]",
    ],
    [
      "an unknown Trigger",
      { id: "odd", kind: "trigger", trigger_ids: ["gone"] },
      "[exact odd]",
    ],
    [
      "an unrecognised Trigger inside a plain sentence",
      { id: "started", kind: "trigger", trigger_ids: ["odd"] },
      "started by [exact trigger odd]",
    ],
    [
      "one unrecognised part of a group",
      {
        id: "both",
        kind: "all",
        children: [
          state("lamp", compare("eq", true)),
          state("lamp", compare("lt", true), { id: "odd" }),
        ],
      },
      "Lamp is on and [exact odd]",
    ],
  ])("leaves %s exact", (_, condition, expected) => {
    expect(say(condition)).toBe(expected);
  });
});

describe(plainStep, () => {
  it.each<[string, AutomationStep, string, string?]>([
    ["turning on", command("lamp", "set", { value: true }), "Turn on Lamp"],
    ["turning off", command("lamp", "set", { value: false }), "Turn off Lamp"],
    ["locking", command("lock", "set", { value: "locked" }), "Lock Lock"],
    ["unlocking", command("lock", "set", { value: "unlocked" }), "Unlock Lock"],
    [
      "a brightness",
      command("dim", "set", { value: 40 }),
      "Set Lamp brightness to 40 %",
    ],
    ["closing", command("garage", "set", { position: 0 }), "Close Garage door"],
    [
      "opening",
      command("garage", "set", { position: 100 }),
      "Open Garage door",
    ],
    [
      "a cover position",
      command("garage", "set", { position: 40 }),
      "Set Garage door to 40 % open",
    ],
    ["stopping", command("garage", "stop", {}), "Stop Garage door"],
    [
      "a thermostat range in milli-Celsius",
      command("thermostat", "set_range", { low: 18_000, high: 24_000 }),
      "Set Thermostat to heat at 18 °C and cool at 24 °C",
    ],
    [
      "a thermostat target",
      command("thermostat", "set_target", { temperature: 21_500 }),
      "Set Thermostat to 21.5 °C",
    ],
    [
      "a thermostat mode",
      command("thermostat", "set_mode", { mode: "heat_cool" }),
      "Set Thermostat to heat & cool",
    ],
    [
      "playback",
      command("speaker", "set_playback", { state: "paused" }),
      "Pause Speaker",
    ],
    [
      "a volume",
      command("speaker", "set_volume", { percent: 30 }),
      "Set the volume of Speaker to 30 %",
    ],
    [
      "a delay",
      { id: "wait", kind: "delay", duration_ms: 18_000_000 },
      "Wait 5 hours",
    ],
    [
      "a notification with its title secondary",
      {
        id: "tell",
        kind: "notification",
        destination_id: "ndst_household",
        title: "Goodnight",
        message: "The house is settled.",
      },
      "Tell Household: “The house is settled.”",
      "Title: “Goodnight”",
    ],
    [
      "another Automation",
      { id: "child", kind: "sub_automation", automation_id: "aut_child" },
      "Run [automation aut_child]",
    ],
  ])("says %s", (_, step, expected, detail) => {
    expect(sayStep(step)).toStrictEqual([expected, detail]);
  });

  it.each<[string, AutomationStep]>([
    [
      "expression parameters",
      {
        id: "act",
        kind: "command",
        entity_id: "lamp",
        operation: "set",
        parameters_expr: "vars.power",
      },
    ],
    ["an Operation the type does not define", command("garage", "close", {})],
    [
      "parameters beyond the recognised ones",
      command("lamp", "set", { value: true, transition: 2 }),
    ],
    ["a value of the wrong type", command("lamp", "set", { value: "on" })],
    [
      "a household unit that is not the canonical one",
      command("us-thermostat", "set_range", { low: 18_000, high: 24_000 }),
    ],
    [
      "an Entity Hearth has not loaded",
      command("unknown", "set", { value: true }),
    ],
    [
      "an expression-valued message",
      {
        id: "tell",
        kind: "notification",
        destination_id: "ndst_household",
        title: "Goodnight",
        message_expr: "vars.summary",
      },
    ],
    [
      "an unknown destination",
      {
        id: "tell",
        kind: "notification",
        destination_id: "ndst_unknown",
        title: "Goodnight",
        message: "Hi",
      },
    ],
    [
      "a Function",
      {
        id: "call",
        kind: "function",
        adapter_id: "blinds",
        function_key: "close-group",
        contract_fingerprint: `sha256-v1:${"0".repeat(64)}`,
        arguments: {},
      },
    ],
    [
      "variables",
      { id: "mark", kind: "set_variables", assignments: { quiet: true } },
    ],
    [
      "a State read",
      { id: "read", kind: "read_state", entity_id: "lux", value_pointer: "" },
    ],
  ])("leaves %s exact", (_, step) => {
    expect(plainStep(facts, step)).toBeUndefined();
  });
});
