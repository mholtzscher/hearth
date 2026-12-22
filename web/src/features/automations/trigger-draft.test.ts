// @vitest-environment node
import { describe, expect, it, vi } from "vitest";

import { editJsonSource } from "../../api/automation-json";
import type { Device, Entity } from "../../api/types";
import {
  documentValue,
  editAutomationDocument,
  readAutomationDocument,
  sequenceDocument,
} from "./document";
import type { FlowFacts } from "./flow/flow-facts";
import { eventNames } from "./reading-values";
import {
  convertDuration,
  durationParts,
  durationSeconds,
  moveStage,
  newSequenceDraft,
  newSequenceStage,
} from "./sequence-draft";
import {
  exactSchedule,
  openTrigger,
  prepareTrigger,
  requiresReplacement,
  retargetTrigger,
  scheduleParts,
  scheduleTime,
  sourceOptions,
} from "./trigger-draft";
import type { DeviceDraft, TriggerDraft } from "./trigger-draft";

const entity = (id: string, type: string, support: Entity["support"] = {}) =>
  ({ id, device_id: "room", type: `hearth.${type}/v1`, support }) as Entity;
const button = (names: unknown) =>
  entity("button", "enumevent", { events: { names } });
const sensor = (unit: string, maximum = 100) =>
  entity(unit, "numericsensor", { state: { unit, maximum } });
const distance = sensor("mm");
distance.quantities = {
  "": { unit: "[in_i]", label: "in", fraction_digits: 1 },
};
const facts: FlowFacts = {
  devices: [{ id: "room", name: "Bedroom" } as Device],
  entities: [
    entity("lamp", "power"),
    entity("door", "binarysensor"),
    entity("temperature", "temperature"),
    entity("blind", "cover"),
    button(["double_press"]),
    sensor("Cel"),
    distance,
  ],
  destinations: [],
  automations: [],
  automationsLoaded: true,
};
const wait = '{"id":"wait","kind":"delay","duration_ms":1}';
const plan = (triggers = "", step = wait) =>
  readAutomationDocument(
    `{"name":"Lights","enabled":true,"triggers":[${triggers}],"steps":[${step}]}`
  );
const opened = (source: string) =>
  openTrigger(plan(source).definition.triggers[0], source, facts);
const add = (draft: TriggerDraft) => {
  const result = prepareTrigger(draft, facts, plan());
  if (!result.ok) {
    throw new Error(result.message);
  }
  return result;
};

describe("household schedules", () => {
  it.each([
    ["0 7 * * *", "daily"],
    ["00 07 * * 1-5", "weekdays"],
    ["0 7 * * sun,Sat", "weekends"],
    ["0 7 * * 6,0", "weekends"],
    ["0 7 * * thu,1", "selected"],
    ["0 7 * * 2", "selected"],
    ["0 7 * * tue-fri", "advanced"],
    ["0 7,9 * * MON,FRI", "advanced"],
    ["0 7 * * 1,MON", "advanced"],
  ])("opens %s without normalizing its source", (expression, repeat) => {
    const source = JSON.stringify({ id: "time", kind: "cron", expression });
    const draft = opened(source);
    expect(draft).toMatchObject({ kind: "cron", repeat });
    expect(prepareTrigger(draft, facts, plan(source), "time")).toMatchObject({
      ok: true,
      source,
    });
  });

  it("keeps exact typed expressions and does not guess a time for lists", () => {
    const expression = "  0  7 * * moN,4  ";
    expect(
      add({ kind: "cron", repeat: "advanced", expression }).trigger
    ).toMatchObject({ expression });
    expect(scheduleTime("0 7,9 * * MON,FRI")).toBe("");
    expect(scheduleTime("0 7 * * TUE-FRI")).toBe("07:00");
  });

  it("validates stepped schedules and counts UTF-8 bytes before trimming", () => {
    expect(exactSchedule("*/7 1,2-5/2 * * 1/2")).toBeTruthy();
    expect(exactSchedule("0 7 * * *".padEnd(512))).toBeTruthy();
    expect(exactSchedule(`0 7 * * *${"\u2003".repeat(168)}`)).toBeFalsy();
  });

  it.each(["*/0", "/15", "60", "1,,2", "10-1", "0/1/2", "MON"])(
    "rejects minute component %s",
    (minute) => {
      expect(exactSchedule(`${minute} 0 * * *`)).toBeFalsy();
    }
  );

  it("requires distinct days and a clock time", () => {
    const draft = { kind: "cron", repeat: "selected", time: "07:15" } as const;
    expect(add({ ...draft, days: ["MON", "THU"] }).trigger).toStrictEqual({
      id: "trigger_1",
      kind: "cron",
      expression: "15 7 * * MON,THU",
    });
    expect(
      prepareTrigger({ ...draft, days: [] }, facts, plan()).ok
    ).toBeFalsy();
    expect(
      prepareTrigger({ ...draft, days: ["MON", "MON"] }, facts, plan()).ok
    ).toBeFalsy();
    expect(
      prepareTrigger({ ...draft, time: "24:00", days: ["MON"] }, facts, plan())
        .ok
    ).toBeFalsy();
    expect(
      requiresReplacement(
        scheduleParts("0 7,9 * * MON,FRI"),
        { ...draft, days: [] },
        facts
      )
    ).toBeTruthy();
  });
});

const observation = {
  kind: "observation",
  deviceId: "room",
  entityId: "temperature",
} as const;
const threshold = {
  pointer: "",
  operandSource: "25000",
  operator: "gt",
} as const;
const test = (operator: string, operand: unknown) => ({
  value_pointer: "",
  operator,
  operand,
});

describe("typed observations", () => {
  it("offers household names and disambiguates channels by field then ID", () => {
    const options = sourceOptions(
      {
        ...facts,
        devices: [...facts.devices, { id: "other", name: "Bedroom" } as Device],
        entities: [
          { ...entity("left", "power"), name: "Blinds" },
          { ...entity("right", "power"), name: "Blinds" },
          { ...entity("cover", "cover"), name: "Blinds" },
          { ...entity("socket", "power"), name: "Socket", device_id: "other" },
        ],
      },
      observation
    );
    expect(options.devices).toStrictEqual([
      { value: "room", label: "Bedroom · room" },
      { value: "other", label: "Bedroom · other" },
    ]);
    expect(options.entities).toStrictEqual([
      { value: "left", label: "Blinds · left" },
      { value: "right", label: "Blinds · right" },
      { value: "cover", label: "Blinds · Position, Motion" },
    ]);
  });

  it("distinguishes the whole State from matching reports", () => {
    expect(
      add({ ...observation, match: "first-or-changed" }).trigger
    ).toStrictEqual({
      id: "trigger_1",
      kind: "observation",
      entity_id: "temperature",
      dispositions: ["applied"],
    });
    expect(
      add({ ...observation, match: "report", test: threshold }).trigger
    ).toStrictEqual({
      id: "trigger_1",
      kind: "observation",
      entity_id: "temperature",
      dispositions: ["applied", "unchanged"],
      comparisons: [test("gt", 25_000)],
    });
  });

  it.each([
    ["rise", "temperature", test("lte", 25_000), test("gt", 25_000)],
    ["fall", "temperature", test("gte", 25_000), test("lt", 25_000)],
    ["on", "lamp", test("eq", false), test("eq", true)],
    ["off", "lamp", test("eq", true), test("eq", false)],
  ] as const)(
    "requires a predecessor for %s",
    (match, entityId, previous, current) => {
      const result = add({ ...observation, entityId, match, test: threshold });
      expect(result.trigger).toStrictEqual({
        id: "trigger_1",
        kind: "observation",
        entity_id: entityId,
        dispositions: ["applied"],
        previous_comparisons: [previous],
        comparisons: [current],
      });
      expect(opened(result.source)).toMatchObject({ match, entityId });
    }
  );

  it("does not infer switch semantics from a Boolean or invent missing values", () => {
    for (const draft of [
      { ...observation, entityId: "door", match: "on" },
      { ...observation, match: "rise", test: { operandSource: "25000" } },
      {
        ...observation,
        match: "report",
        test: { pointer: "", operator: "eq" },
      },
      {
        ...observation,
        match: "report",
        test: { ...threshold, operandSource: "1.0000000000000001" },
      },
      {
        ...observation,
        entityId: "blind",
        match: "report",
        test: {
          pointer: "/motion",
          operator: "eq",
          operandSource: '"stopped"',
        },
      },
    ] satisfies DeviceDraft[]) {
      expect(prepareTrigger(draft, facts, plan()).ok).toBeFalsy();
    }
  });

  it("retains compatible thresholds only across equal canonical units and bounds", () => {
    const draft = {
      ...observation,
      entityId: "Cel",
      match: "report",
      test: { ...threshold, operandSource: "10" },
    } as const;
    expect(retargetTrigger(draft, facts, sensor("Cel"))).toStrictEqual(draft);
    for (const target of [
      sensor("Cel", 9),
      sensor("mm"),
      entity("lamp", "power"),
    ]) {
      expect(retargetTrigger(draft, facts, target)).toMatchObject({ test: {} });
    }
  });
});

const event = {
  kind: "entity_event",
  deviceId: "room",
  entityId: "button",
} as const;

describe("advertised events", () => {
  it("separates empty support from absent, malformed and non-event support", () => {
    expect(eventNames(button([]))).toStrictEqual([]);
    for (const names of [
      undefined,
      "press",
      ["press", 3],
      ["Press"],
      [""],
      ["a".repeat(64)],
    ]) {
      expect(eventNames(button(names))).toBeUndefined();
    }
    expect(eventNames(button(["a".repeat(63)]))).toStrictEqual([
      "a".repeat(63),
    ]);
    expect(
      eventNames(entity("fake", "power", { events: { names: ["press"] } }))
    ).toBeUndefined();
  });

  const chosen = { ...event, eventName: "double_press" };

  it("requires an explicit choice even for a sole option", () => {
    expect(prepareTrigger(event, facts, plan())).toMatchObject({
      ok: false,
      field: "eventName",
    });
    expect(add(chosen).trigger).toStrictEqual({
      id: "trigger_1",
      entity_id: "button",
      kind: "entity_event",
      event_name: "double_press",
    });
  });

  it("rechecks device ownership and refreshed names", () => {
    const changed = button(["single_press"]);
    expect(retargetTrigger(chosen, facts, changed)).toMatchObject(chosen);
    expect(
      prepareTrigger(chosen, { ...facts, entities: [changed] }, plan())
    ).toMatchObject({
      ok: false,
      field: "eventName",
    });
    expect(
      prepareTrigger(chosen, { ...facts, devices: [] }, plan()).ok
    ).toBeFalsy();
    expect(
      prepareTrigger(
        chosen,
        {
          ...facts,
          entities: [{ ...button(["double_press"]), device_id: "elsewhere" }],
        },
        plan()
      ).ok
    ).toBeFalsy();
  });
});

const stage = {
  ...newSequenceStage(),
  entityId: "lamp",
  deviceId: "room",
  test: { pointer: "", operator: "eq", operandSource: "true" },
  amount: "5",
  unit: "minutes",
} as const;

const hold = { kind: "sequence", stages: [stage] } satisfies TriggerDraft;

describe("single-stage sequences", () => {
  it("emits the single current test and exact seconds", () => {
    const result = add(hold);
    expect(result.trigger).toStrictEqual({
      id: "trigger_1",
      kind: "sequence",
      stages: [
        {
          entity_id: "lamp",
          for_seconds: 300,
          comparisons: [test("eq", true)],
        },
      ],
    });
    expect(opened(result.source)).toMatchObject({
      kind: "sequence",
      stages: [{ test: stage.test, amount: "5", unit: "minutes" }],
    });
    expect(
      prepareTrigger(
        { ...hold, stages: [{ ...stage, test: {} }] },
        facts,
        plan()
      ).ok
    ).toBeFalsy();
  });

  it("rejects a window with one stage and accepts eight repeated Entities", () => {
    expect(
      prepareTrigger(
        {
          ...hold,
          within: { amount: "5", unit: "hours" },
        },
        facts,
        plan()
      )
    ).toMatchObject({ ok: false, field: "within" });
    const stages = Array.from({ length: 8 }, () => ({
      ...stage,
      key: newSequenceStage().key,
    }));
    const created = add({ kind: "sequence", stages });
    expect(created.trigger).toMatchObject({
      stages: stages.map(() => ({ entity_id: "lamp" })),
    });
  });

  it("uses integral units without rounding", () => {
    expect(durationParts(61)).toStrictEqual({ amount: "61", unit: "seconds" });
    expect(durationParts(7200)).toStrictEqual({ amount: "2", unit: "hours" });
    expect(convertDuration("61", "seconds", "minutes")).toBeUndefined();
    expect(convertDuration("120", "seconds", "minutes")).toBe("2");
  });

  it("accepts inclusive duration limits and rejects invalid or overflowing amounts", () => {
    expect(durationSeconds("1", "seconds")).toBe(1);
    expect(durationSeconds("30", "days")).toBe(2_592_000);
    expect(durationSeconds("2592000", "seconds")).toBe(2_592_000);
    for (const amount of [
      "",
      " ",
      "0",
      "-1",
      "1.0",
      "1.5",
      "1e3",
      "2592001",
      "9".repeat(400),
    ]) {
      expect(
        prepareTrigger(
          { ...hold, stages: [{ ...stage, amount, unit: "seconds" }] },
          facts,
          plan()
        ).ok
      ).toBeFalsy();
    }
  });
});

const opaque =
  '{"value_pointer":"","operator":"eq","operand":{"n":9007199254740993}}';
const decimal =
  '{"value_pointer":"","operator":"gt","operand":1.0000000000000001}';
const custom = `{"id":"start","kind":"observation","entity_id":"Cel","dispositions":["applied"],"comparisons":[${decimal},${opaque}],"previous_comparisons":[{"value_pointer":"","operator":"eq","operand":null}]}`;

describe("source-backed edits", () => {
  it.each([
    ["position", "5.0e1", "50"],
    ["motion", String.raw`"op\u0065ning"`, '"opening"'],
  ])("keeps equivalent %s tokens in guided edits", (field, saved, input) => {
    const source = `{"id":"held","kind":"sequence","stages":[{"entity_id":"blind","for_seconds":61,"comparisons":[{"value_pointer":"/${field}","operator":"eq","operand":${saved}}]}]}`;
    const draft = opened(source);
    if (draft.kind !== "sequence") {
      throw new Error("Expected a guided hold");
    }
    const result = prepareTrigger(
      {
        ...draft,
        stages: [
          {
            ...draft.stages[0],
            test: {
              ...draft.stages[0].test,
              operator: "ne",
              operandSource: input,
            },
          },
        ],
      },
      facts,
      plan(source),
      "held"
    );
    expect(result).toMatchObject({
      ok: true,
      source: source.replace('"eq"', '"ne"'),
    });
  });

  it("keeps both groups and exact structured and null operands through an Advanced edit", () => {
    expect(opened(custom)).toStrictEqual({ kind: "advanced", source: custom });
    const source = editJsonSource(custom, ["dispositions"], '["unchanged"]');
    expect(
      prepareTrigger({ kind: "advanced", source }, facts, plan(custom), "start")
    ).toMatchObject({ ok: true, source });
    expect(
      prepareTrigger(
        {
          kind: "advanced",
          source: source.replace("9007199254740993", "9007199254740992"),
        },
        facts,
        plan(custom),
        "start"
      ).ok
    ).toBeFalsy();
  });

  it("never rounds two distinct thresholds into a crossing or widens an applied-only rule", () => {
    const previous = '{"value_pointer":"","operator":"lte","operand":1}';
    for (const source of [
      `{"id":"a","kind":"observation","entity_id":"Cel","dispositions":["applied"],"previous_comparisons":[${previous}],"comparisons":[${decimal}]}`,
      `{"id":"a","kind":"observation","entity_id":"lamp","dispositions":["applied"],"comparisons":[${JSON.stringify(test("eq", true))}]}`,
      `{"id":"a","kind":"sequence","stages":[{"entity_id":"mm","for_seconds":61,"comparisons":[${previous}]}]}`,
      `{"id":"a","kind":"sequence","stages":[{"entity_id":"missing","for_seconds":61,"comparisons":[${previous}]}]}`,
    ]) {
      expect(opened(source)).toStrictEqual({ kind: "advanced", source });
    }
  });

  it("patches only the duration without rewriting an exact threshold or sibling Trigger", () => {
    const source = `{"kind":"sequence","id":"held","stages":[{"entity_id":"Cel","comparisons":[${decimal}],"for_seconds":61}]}`;
    const document = plan(`${custom},${source}`);
    const draft = opened(source);
    if (draft.kind !== "sequence") {
      throw new Error("Expected a guided hold");
    }
    const candidate = prepareTrigger(
      { ...draft, stages: [{ ...draft.stages[0], amount: "62" }] },
      facts,
      document,
      "held"
    );
    if (!candidate.ok) {
      throw new Error(candidate.message);
    }
    expect(candidate.source).toBe(source.replace(":61", ":62"));
    const edited = editAutomationDocument(
      document,
      ["triggers", 1],
      candidate.source
    );
    expect(documentValue(edited, ["triggers", 0])).toBe(custom);
    expect(documentValue(document, ["triggers", 1])).toBe(source);
  });

  it("preserves references on replacement and refuses removal, stale IDs and a 33rd Trigger", () => {
    const step = `{"id":"if","kind":"if","conditions":{"id":"started","kind":"trigger","trigger_ids":["start"]},"then":[${wait}]}`;
    const document = plan(custom, step);
    expect(prepareTrigger(hold, facts, document, "start")).toMatchObject({
      ok: true,
      trigger: { id: "start", kind: "sequence" },
    });
    expect(prepareTrigger(hold, facts, document, "gone").ok).toBeFalsy();
    expect(() => sequenceDocument(document, ["triggers"], () => [])).toThrow(
      /existing Trigger/u
    );
    const full = plan(
      Array.from(
        { length: 32 },
        (_, i) => `{"kind":"cron","id":"t${i}","expression":"0 7 * * *"}`
      ).join(",")
    );
    expect(prepareTrigger(hold, facts, full)).toMatchObject({
      ok: false,
      field: "document",
    });
  });
});

describe("sequence Triggers", () => {
  const first = `{"entity_id":"Cel","comparisons":[${decimal},${decimal}],"for_seconds":15}`;
  const second =
    '{"entity_id":"lamp","comparisons":[{"value_pointer":"","operator":"eq","operand":false}],"for_seconds":60}';
  const source = `{"kind":"sequence","id":"dryer","stages":[${first},${second}],"within_seconds":14400}`;

  it("creates and reopens independently keyed stages without randomUUID", () => {
    vi.stubGlobal("crypto", {});
    try {
      const created = newSequenceDraft();
      const restored = opened(source);
      if (restored.kind !== "sequence") {
        throw new Error("Expected guided sequence");
      }
      const stages = [...created.stages, ...restored.stages];
      expect(new Set(stages.map((item) => item.key)).size).toBe(3);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("reopens, moves and submits exact operands without local keys", () => {
    const draft = opened(source);
    if (draft.kind !== "sequence") {
      throw new Error("Expected guided sequence");
    }
    expect(draft.within).toStrictEqual({ amount: "4", unit: "hours" });
    const moved = moveStage(draft, 1, 0);
    const created = add(moved);
    expect(created.source).toContain(`[${decimal},${decimal}]`);
    expect(created.trigger).toMatchObject({
      kind: "sequence",
      stages: [{ entity_id: "lamp" }, { entity_id: "Cel" }],
      within_seconds: 14_400,
    });
    expect(opened(created.source)).toMatchObject({ kind: "sequence" });
  });

  it("removes the window without persisting local keys", () => {
    const moved = opened(source);
    if (moved.kind !== "sequence") {
      throw new Error("Expected guided sequence");
    }
    moved.within = undefined;
    const edited = prepareTrigger(moved, facts, plan(source), "dryer");
    expect(edited).toMatchObject({ ok: true, trigger: { id: "dryer" } });
    if (!edited.ok) {
      throw new Error(edited.message);
    }
    expect(edited.source).not.toContain("within_seconds");
    expect(edited.source).not.toContain('"key"');
  });

  it("reports the displayed stage and validates the optional window", () => {
    const draft = opened(source);
    if (draft.kind !== "sequence") {
      throw new Error("Expected guided sequence");
    }
    draft.within = { amount: "31", unit: "days" };
    expect(prepareTrigger(draft, facts, plan())).toMatchObject({
      ok: false,
      field: "within",
    });
    draft.stages[0].amount = "0.5";
    expect(prepareTrigger(moveStage(draft, 0, 1), facts, plan())).toMatchObject(
      {
        ok: false,
        field: "stages[1].amount",
        message: expect.stringContaining("Stage 2"),
      }
    );
  });
});
