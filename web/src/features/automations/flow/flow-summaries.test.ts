// @vitest-environment node
import { describe, expect, it } from "vitest";

import { fixtureEntity } from "../../../../.storybook/fixtures";
import {
  automationJsonFieldSource,
  parseAutomationResponse,
} from "../../../api/automation-json";
import type {
  AutomationBranchCondition,
  AutomationComparison,
  AutomationCondition,
  AutomationIfStep,
  AutomationObservationTrigger,
  AutomationStateCondition,
} from "../../../api/types";
import type { FlowFacts } from "./flow-facts";
import { panelTitle } from "./flow-panel";
import { flowSummaries } from "./flow-summaries";

const facts: FlowFacts = {
  entities: [
    fixtureEntity(1, { id: "deck", name: "Deck", type: "hearth.power/v1" }),
    fixtureEntity(1, {
      id: "level",
      name: "Patio",
      type: "hearth.brightness/v1",
    }),
    fixtureEntity(1, {
      id: "temp",
      name: "Bedroom temperature",
      type: "hearth.temperature/v1",
      quantities: { "": { unit: "Cel", label: "°C", fraction_digits: 1 } },
    }),
    fixtureEntity(1, {
      id: "contact",
      name: "Door open",
      type: "hearth.binarysensor/v1",
    }),
    fixtureEntity(1, {
      id: "button",
      name: "Hall button",
      type: "hearth.enumevent/v1",
      support: { events: { names: ["double_press"] } },
    }),
    fixtureEntity(1, {
      id: "fahrenheit",
      name: "Kitchen",
      type: "hearth.temperature/v1",
      quantities: { "": { unit: "[degF]", label: "°F", fraction_digits: 1 } },
    }),
    fixtureEntity(1, {
      id: "pressure",
      name: "Barometer",
      type: "hearth.pressure/v1",
      quantities: {
        "": { unit: "[in_i'Hg]", label: "inHg", fraction_digits: 2 },
      },
    }),
    fixtureEntity(1, { id: "garage", name: "Garage", type: "hearth.cover/v1" }),
  ],
  devices: [],
  destinations: [{ id: "family", name: "Family" }],
  automations: [{ id: "close", name: "Close the house" }],
  automationsLoaded: true,
};
const words = flowSummaries(facts);
const comparison = (
  operator: AutomationComparison["operator"],
  operand: unknown,
  pointer = ""
): AutomationComparison => ({ operator, operand, value_pointer: pointer });

const on: AutomationObservationTrigger = {
  id: "deck-on",
  kind: "observation",
  entity_id: "deck",
  dispositions: ["applied"],
  comparisons: [comparison("eq", true)],
  previous_comparisons: [comparison("eq", false)],
};

describe("binary sensors on the canvas", () => {
  const pantry = {
    id: "pantry",
    name: "Kitchen Pantry Door",
    kind: "sensor",
    adapter_name: "Pantry",
    name_override: null,
  };
  const dryer = { ...pantry, id: "dryer", name: "Dryer" };
  const door = fixtureEntity(1, {
    id: "door",
    device_id: pantry.id,
    name: "Contact",
    type: "hearth.binarysensor/v1",
    support: { state: { binary_kind: "contact" } },
  });
  const drum = {
    ...door,
    id: "drum",
    device_id: dryer.id,
    name: "Vibration",
    support: { state: { binary_kind: "vibration" } },
  };
  const sensors = {
    ...facts,
    devices: [pantry, dryer],
    entities: [door, drum],
  };
  const canvas = flowSummaries(sensors);
  const opening = { ...on, id: "open", entity_id: door.id };
  const closing = {
    ...opening,
    id: "close",
    comparisons: [comparison("eq", false)],
    previous_comparisons: [comparison("eq", true)],
  };
  const source = {
    kind: "trigger" as const,
    id: "source",
    trigger_ids: [opening.id],
  };
  const held = {
    kind: "sequence" as const,
    id: "hold",
    stages: [
      { entity_id: door.id, comparisons: closing.comparisons, for_seconds: 1 },
    ],
  };

  it.each([
    ["opens", opening, door, pantry.name, "opening"],
    ["closes", closing, door, pantry.name, "closing"],
    ["starts vibrating", opening, drum, dryer.name, "starting to vibrate"],
    ["stops vibrating", closing, drum, dryer.name, "stopping vibration"],
  ] as const)(
    "describes %s and its reference",
    (action, edge, sensor, name, event) => {
      const trigger = { ...edge, entity_id: sensor.id };
      const card = canvas.triggerCard(trigger, true);
      expect(card.subject).toBe(name);
      expect(card.detail?.toLowerCase()).toBe(action);
      const reference = canvas.conditionCard(
        { ...source, trigger_ids: [trigger.id] },
        [],
        [trigger],
        true
      );
      expect(reference.subject).toBe(`Started by: ${name} ${event}`);
      expect(reference.parts).toContainEqual({
        part: { entity: sensor.id },
        text: name,
      });
    }
  );

  it("keeps shared summaries unchanged", () => {
    const detail =
      "reports a change to the whole State · value = true · previously value = false";
    expect(canvas.triggerCard(opening)).toMatchObject({
      subject: "Contact",
      detail,
    });
    expect(canvas.conditionCard(source, [], [opening]).subject).toBe(
      `started by Contact ${detail}`
    );
    expect(canvas.triggerCard(held).detail).toBe("stays false for 1 second");
  });

  it("keeps classified sensor wording out of Trigger and Check panels", () => {
    const triggers = [opening];
    const step = parseAutomationResponse<AutomationIfStep>(
      `{"id":"check","kind":"if","then":[],"conditions":${JSON.stringify(source)}}`
    );
    const definition = {
      name: "Pantry",
      enabled: true,
      triggers,
      steps: [step],
    };
    const title =
      "Contact reports a change to the whole State · value = true · previously value = false";
    expect(
      panelTitle(
        { kind: "start", definition, trigger: opening },
        canvas,
        triggers
      ).title
    ).toBe(title);
    expect(
      panelTitle({ kind: "check", path: ["steps", 0], step }, canvas, triggers)
        .title
    ).toBe(`started by ${title}`);
  });

  it("keeps current State separate from grouped Trigger references", () => {
    const state = {
      kind: "entity_state" as const,
      id: "current",
      entity_id: door.id,
      ...comparison("eq", true),
    };
    expect(canvas.conditionCard(state, [], [], true)).toStrictEqual(
      canvas.conditionCard(state, [], [])
    );
    const group = canvas.conditionCard(
      {
        kind: "all",
        id: "group",
        children: [state, { ...source, trigger_ids: ["open", "close"] }],
      },
      [],
      [opening, closing],
      true
    );
    expect(group.subject).toContain(
      "and (Started by: Kitchen Pantry Door opening or Kitchen Pantry Door closing)"
    );
    expect(group.parts?.map(({ text }) => text).join("")).toBe(group.subject);
  });

  it("distinguishes duplicate devices and channels in references", () => {
    const twin = { ...door, id: "twin", device_id: "other" };
    const side = { ...door, id: "side", name: "Side" };
    const labels = flowSummaries({
      ...sensors,
      devices: [pantry, { ...pantry, id: twin.device_id }],
      entities: [door, twin, side],
    });
    for (const sensor of [door, twin]) {
      expect(
        labels.triggerCard({ ...opening, entity_id: sensor.id }, true).subject
      ).toContain(sensor.id);
    }
    for (const sensor of [door, twin, side]) {
      const trigger = { ...opening, entity_id: sensor.id };
      const { subject } = labels.triggerCard(trigger, true);
      expect(subject).toContain(pantry.name);
      expect(subject).toContain(sensor.name);

      expect(labels.conditionCard(source, [], [trigger], true).subject).toBe(
        `Started by: ${subject} opening`
      );
    }
  });

  it.each(["duplicate", "missing"])("retains IDs for a %s reference", (id) => {
    const triggers =
      id === "missing" ? [opening] : [opening, { ...opening, id }];
    const { subject } = canvas.conditionCard(
      { ...source, trigger_ids: [opening.id, id] },
      [],
      triggers,
      true
    );
    expect(subject).toContain(`open or ${id}`);
  });

  it("distinguishes first and unchanged reports from proven edges", () => {
    const first = { ...opening, previous_comparisons: [] };
    expect(canvas.triggerCard(first, true).detail).toContain(
      "reports for the first time or its whole State changes"
    );
    expect(
      canvas.triggerCard({ ...first, dispositions: ["unchanged"] }, true).detail
    ).toContain("reports an unchanged State");
    const repeats: AutomationObservationTrigger = {
      ...first,
      dispositions: ["applied", "unchanged"],
    };
    expect(canvas.triggerCard(repeats, true).detail).toBe(
      "reports open, including repeats"
    );
    expect(canvas.conditionCard(source, [], [repeats], true).subject).toContain(
      "including repeats"
    );
    expect(
      canvas.triggerCard(
        { ...opening, dispositions: repeats.dispositions },
        true
      ).detail
    ).toContain("reports a reading, including repeats");
  });

  it("keeps holds and limits and collapses only a single sensor's stages", () => {
    expect(canvas.triggerCard(held, true).detail?.toLowerCase()).toBe(
      "stays closed for 1 second"
    );
    const vibrating = {
      entity_id: drum.id,
      comparisons: [comparison("eq", true)],
      for_seconds: 15,
    };
    const cycle = {
      ...held,
      stages: [
        vibrating,
        { ...vibrating, comparisons: closing.comparisons, for_seconds: 60 },
      ],
    };
    const card = canvas.triggerCard(cycle, true);
    expect(card.subject).toBe("Dryer");
    expect(card.detail).toMatch(
      /^vibrating for 15 seconds → still for 1 minute$/iu
    );
    const mixed = {
      ...held,
      stages: [...held.stages, vibrating],
      within_seconds: 120,
    };
    const { subject, detail } = canvas.triggerCard(mixed, true);
    const reference = canvas.conditionCard(
      { ...source, trigger_ids: [mixed.id] },
      [],
      [mixed],
      true
    );
    for (const text of [`${subject} ${detail}`, reference.subject]) {
      expect(text).toContain("within 2 minutes");
      expect(text).toMatch(/Kitchen Pantry Door.*closed for 1 second/iu);
      expect(text).toMatch(/Dryer.*vibrating for 15 seconds/iu);
    }
  });

  it.each([
    { support: {} },
    { support: { state: { binary_kind: "motion" } } },
    { type: "hearth.power/v1" },
  ])("preserves existing predicates for %o", (overrides) => {
    const fallback = flowSummaries({
      ...sensors,
      entities: [{ ...door, ...overrides }],
    });
    expect(fallback.triggerCard(opening, true)).toStrictEqual(
      fallback.triggerCard(opening)
    );
    expect(fallback.triggerCard(held, true)).toStrictEqual(
      fallback.triggerCard(held)
    );
  });

  it.each([
    { comparisons: [comparison("eq", "true")] },
    { comparisons: [comparison("ne", false)] },
    { comparisons: [comparison("eq", true, "/other")] },
    { comparisons: [comparison("eq", true), comparison("ne", null)] },
  ])("keeps exact criteria for $comparisons", ({ comparisons }) => {
    for (const trigger of [
      { ...opening, comparisons },
      { ...opening, previous_comparisons: comparisons },
      { ...held, stages: [{ ...held.stages[0], comparisons }] },
    ]) {
      expect(canvas.triggerCard(trigger, true).detail).toBe(
        canvas.triggerCard(trigger).detail
      );
    }
  });
});

describe("starting a flow", () => {
  it("distinguishes changes from reports, even with explicit previous state", () => {
    expect(words.triggerCard(on)).toStrictEqual({
      subject: "Deck",
      detail: "turns on",
    });
    expect(
      words.triggerCard({
        ...on,
        previous_comparisons: [],
        dispositions: ["applied", "unchanged"],
      }).detail
    ).toBe("reports on, including repeats");
    expect(
      words.triggerCard({ ...on, dispositions: ["unchanged"] }).detail
    ).toBe(
      "reports an unchanged State · value = true · previously value = false"
    );
  });

  it("only calls a threshold a crossing when pinned by the previous reading", () => {
    const warm = {
      ...on,
      entity_id: "temp",
      comparisons: [comparison("gt", 25_000)],
      previous_comparisons: [comparison("lte", 25_000)],
    };
    expect(words.triggerCard(warm)).toStrictEqual({
      subject: "Bedroom temperature",
      detail: "rises above 25 °C",
    });
    expect(
      words.triggerCard({ ...warm, previous_comparisons: [] }).detail
    ).toBe(
      "reports for the first time or its whole State changes · value > 25 °C"
    );
  });

  it("counts a first report and sibling changes without inferring a transition", () => {
    const first = { ...on, previous_comparisons: [] };
    expect(words.triggerCard(first).detail).toBe(
      "reports for the first time or its whole State changes · value = true"
    );
    expect(
      words.triggerCard({ ...first, entity_id: "garage", comparisons: [] })
        .detail
    ).toBe("reports for the first time or its whole State changes");
    expect(
      words.triggerCard({
        ...first,
        entity_id: "garage",
        comparisons: [comparison("eq", "idle", "/motion")],
      }).detail
    ).toBe(
      'reports for the first time or its whole State changes · motion = "idle"'
    );
  });

  it("needs both switch values and never infers contact polarity from a name", () => {
    expect(
      words.triggerCard({
        ...on,
        comparisons: [comparison("eq", false)],
        previous_comparisons: [comparison("eq", true)],
      }).detail
    ).toBe("turns off");
    expect(words.triggerCard({ ...on, entity_id: "contact" }).detail).toBe(
      "reports a change to the whole State · value = true · previously value = false"
    );
    expect(
      words.triggerCard({
        ...on,
        previous_comparisons: [comparison("ne", true)],
      }).detail
    ).toBe(
      "reports a change to the whole State · value = true · previously value ≠ true"
    );
  });

  it("distinguishes repeats, falling thresholds and extra tests in household units", () => {
    const cold = {
      ...on,
      entity_id: "fahrenheit",
      comparisons: [comparison("lt", 25_000)],
      previous_comparisons: [comparison("gte", 25_000)],
    };
    expect(words.triggerCard(cold).detail).toBe("drops below 77 °F");
    expect(
      words.triggerCard({
        ...cold,
        dispositions: ["unchanged", "applied"],
        previous_comparisons: [],
        comparisons: [comparison("gt", 25_000)],
      }).detail
    ).toBe("reports above 77 °F, including repeats");
    expect(
      words.triggerCard({
        ...cold,
        comparisons: [...cold.comparisons, comparison("gt", 0)],
      }).detail
    ).toBe(
      "reports a change to the whole State · value < 77 °F and value > 32 °F · previously value ≥ 77 °F"
    );
    expect(
      words.triggerCard({
        ...cold,
        previous_comparisons: [comparison("gte", 25_000, "/other")],
      }).detail
    ).toBe(
      "reports a change to the whole State · value < 25000 mCel · previously unavailable reading ≥ 25000"
    );
  });

  it("keeps non-terminating conversions in the known canonical unit", () => {
    expect(
      words.triggerCard({
        ...on,
        entity_id: "pressure",
        comparisons: [comparison("gt", 1000)],
        previous_comparisons: [comparison("lte", 1000)],
      }).detail
    ).toBe(
      "reports a change to the whole State · value > 1000 hPa · previously value ≤ 1000 hPa"
    );
  });

  it("shows all held tests, including literal null, and exact integral durations", () => {
    const stage = {
      entity_id: "deck",
      comparisons: [comparison("eq", true)],
      for_seconds: 300,
    };
    const held = { kind: "sequence" as const, id: "hold", stages: [stage] };
    expect(words.triggerCard(held)).toStrictEqual({
      subject: "Deck",
      detail: "stays on for 5 minutes",
    });
    expect(
      words.triggerCard({
        ...held,
        stages: [
          {
            ...stage,
            for_seconds: 61,
            comparisons: [comparison("eq", true), comparison("ne", null)],
          },
        ],
      }).detail
    ).toBe("value = true and value ≠ null for 61 seconds");
  });

  it.each([
    ["15 7 * * MON,THU", /^it's 7:15\sAM on Monday and Thursday$/u],
    ["15 7 * * 1,4", /^it's 7:15\sAM on Monday and Thursday$/u],
    ["15 7 * * MON-5", /^it's 7:15\sAM on weekdays$/u],
    ["15 7 * * SUN,SAT", /^it's 7:15\sAM on weekends$/u],
  ] as const)("reads %s as household wall time", (expression, expected) => {
    expect(
      words.triggerCard({ id: "a", kind: "cron", expression }).subject
    ).toMatch(expected);
  });

  it("keeps every comparison when the entity is unresolved", () => {
    expect(
      words.triggerCard({
        ...on,
        entity_id: "ent_missing",
        comparisons: [
          comparison("gte", 10, "/level"),
          comparison("lt", 30, "/level"),
        ],
        previous_comparisons: [comparison("ne", "idle", "/mode")],
      })
    ).toStrictEqual({
      subject: "ent_missing",
      code: true,
      detail:
        'reports a change to the whole State · unavailable reading ≥ 10 and unavailable reading < 30 · previously unavailable reading ≠ "idle"',
    });
  });

  it.each([
    ["25000.0", "25000", "rises above 25 °C"],
    [
      "1.0000000000000001",
      "1",
      "reports a change to the whole State · value > 1 mCel · previously value ≤ 1.0000000000000001 mCel",
    ],
  ])("compares exact thresholds %s and %s", (previous, current, expected) => {
    const { definition } = parseAutomationResponse<{
      definition: { triggers: AutomationObservationTrigger[] };
    }>(`{"definition":{"steps":[],"triggers":[{
      "kind":"observation","id":"warm","entity_id":"temp","dispositions":["applied"],
      "comparisons":[{"value_pointer":"","operator":"gt","operand":${current}}],
      "previous_comparisons":[{"value_pointer":"","operator":"lte","operand":${previous}}]
    }]}}`);
    expect(words.triggerCard(definition.triggers[0]).detail).toBe(expected);
  });

  it("keeps structured operands in JSON and out of trigger summaries", () => {
    const { definition } = parseAutomationResponse<{
      definition: { triggers: AutomationObservationTrigger[] };
    }>(`{"definition":{"steps":[],"triggers":[{
      "kind":"observation","id":"change","entity_id":"deck","dispositions":["applied"],
      "comparisons":[{"value_pointer":"","operator":"eq","operand":{"a":[9007199254740993]}}],
      "previous_comparisons":[{"value_pointer":"","operator":"eq","operand":{"a":[9007199254740992]}}]
    }]}}`);
    expect(words.triggerCard(definition.triggers[0]).detail).toBe(
      "reports a change to the whole State · Saved comparison · previously Saved comparison"
    );
  });

  describe("event trigger labels", () => {
    const device = {
      id: "remote",
      name: "Simulated button",
      kind: "button",
      adapter_name: "Button",
      name_override: null,
    };
    const source = fixtureEntity(1, {
      id: "press",
      name: "Events",
      type: "hearth.enumevent/v1",
      device_id: device.id,
    });
    const trigger = {
      id: "start",
      kind: "entity_event" as const,
      entity_id: source.id,
      event_name: "double_press",
    };

    it("keeps the device name on the entity token in conditions", () => {
      const condition = flowSummaries({
        ...facts,
        entities: [source],
        devices: [device],
      }).conditionCard(
        { kind: "trigger", id: "source", trigger_ids: [trigger.id] },
        [],
        [trigger]
      );
      expect(condition.subject).toBe(
        "started by Simulated button sends “Double press”"
      );
      expect(condition.parts).toContainEqual({
        part: { entity: source.id },
        text: "Simulated button",
      });
    });

    const preview = (entities = [source], devices = [device]) =>
      flowSummaries({ ...facts, entities, devices }).triggerCard(trigger);

    it("names an event source by its device without hiding distinct channels", () => {
      expect(preview()).toStrictEqual({
        subject: "Simulated button",
        detail: "sends “Double press”",
      });
      expect(preview([{ ...source, name: "Action" }]).subject).toBe(
        "Simulated button"
      );
      expect(
        preview([
          { ...source, name: "Top button" },
          { ...source, id: "bottom", name: "Bottom button" },
        ]).subject
      ).toBe("Simulated button (Top button)");
    });

    it("keeps the entity label when the device cannot tell sources apart", () => {
      expect(
        preview(
          [source, { ...source, id: "twin", device_id: "twin" }],
          [device, { ...device, id: "twin" }]
        ).subject
      ).toBe("Events (press)");
      expect(preview([source, { ...source, id: "second" }]).subject).toBe(
        "Events (press)"
      );
      expect(preview([source], []).subject).toBe("Events");
      expect(preview([])).toStrictEqual({
        subject: "press",
        code: true,
        detail: "sends “Double press”",
      });
    });
  });

  it("keeps schedule, event and held-state specifics", () => {
    expect(
      words.triggerCard({ id: "a", kind: "cron", expression: "*/5 * * * *" })
    ).toStrictEqual({
      subject: "Every 5 minutes",
    });
    expect(
      words.triggerCard({ id: "b", kind: "cron", expression: "0 0 1 * *" })
    ).toStrictEqual({
      subject: "0 0 1 * *",
      code: true,
    });
    expect(
      words.triggerCard({
        kind: "entity_event",
        id: "c",
        entity_id: "button",
        event_name: "double_press",
      })
    ).toStrictEqual({ subject: "Hall button", detail: "sends “Double press”" });
    expect(
      words.triggerCard({
        kind: "sequence",
        id: "d",
        stages: [
          {
            entity_id: "deck",
            comparisons: [comparison("eq", true)],
            for_seconds: 120,
          },
        ],
      }).detail
    ).toBe("stays on for 2 minutes");
  });
});

describe("flow conditions", () => {
  const state: AutomationStateCondition = {
    kind: "entity_state",
    id: "check",
    entity_id: "deck",
    ...comparison("eq", true),
    max_age_seconds: 60,
  };

  it("keeps an unknown reading's structured operand out of the panel title", () => {
    const { definition } = parseAutomationResponse<{
      definition: { steps: AutomationIfStep[] };
    }>(`{"definition":{"steps":[{"id":"check","kind":"if","then":[],"conditions":{
      "kind":"entity_state","id":"unknown","entity_id":"deck","value_pointer":"/private_field",
      "operator":"eq","operand":{"private":[9007199254740993]}
    }}]}}`);
    const [step] = definition.steps;
    expect(
      panelTitle({ kind: "check", path: ["steps", 0], step }, words, []).title
    ).toBe("Deck Unavailable reading");
    expect(automationJsonFieldSource(step.conditions, "operand")).toBe(
      '{"private":[9007199254740993]}'
    );
  });

  it("preserves literal spaces in code and exact operands alongside units", () => {
    const { definition } = parseAutomationResponse<{
      definition: { steps: AutomationIfStep[] };
    }>(`{"definition":{"steps":[{"id":"check","kind":"if","then":[],"conditions":{
      "kind":"all","id":"group","children":[
        {"kind":"expression","id":"name","expr":"vars.name == \\"A\u00A0B\\""},
        {"kind":"entity_state","id":"label","entity_id":"deck","value_pointer":"/name","operator":"eq","operand":"A\u00A0B"},
        {"kind":"entity_state","id":"warm","entity_id":"temp","value_pointer":"","operator":"gt","operand":25000}
      ]
    }}]}}`);
    const [step] = definition.steps;
    const group = step.conditions;
    if (group.kind !== "all") {
      throw new Error("Expected a group");
    }
    const [expression, operand] = group.children;
    const inspect = (conditions: AutomationBranchCondition) =>
      panelTitle(
        { kind: "check", path: ["steps", 0], step: { ...step, conditions } },
        words,
        []
      ).title;
    const expr = 'vars.name == "A\u00A0B"';
    expect(words.conditionCard(expression, [], [])).toStrictEqual({
      subject: expr,
      code: true,
    });
    expect(inspect(expression)).toBe(expr);
    expect(words.conditionCard(operand, [], []).detail).toBe(
      'unavailable reading = "A\u00A0B"'
    );
    const expected =
      'all of these: vars.name == "A\u00A0B"; Deck unavailable reading = "A\u00A0B"; Bedroom temperature is above 25 °C';
    expect(words.conditionCard(group, [], []).subject).toBe(expected);
    expect(inspect(group)).toBe(expected);
  });

  it("keeps only the non-round-tripping leaf exact", () => {
    const { definition } = parseAutomationResponse<{
      definition: { conditions: AutomationCondition };
    }>(`{"definition":{"steps":[],"conditions":{"kind":"all","children":[
      {"kind":"entity_state","entity_id":"deck","value_pointer":"","operator":"eq","operand":true},
      {"kind":"entity_state","entity_id":"temp","value_pointer":"","operator":"gt","operand":1.0000000000000001}
    ]}}}`);
    const expected =
      "Deck is on and Bedroom temperature value > 1.0000000000000001";
    const condition = definition.conditions;
    expect(words.conditionCard(condition, [], []).subject).toBe(expected);
    expect(
      panelTitle(
        { kind: "admission", condition, path: ["conditions"] },
        words,
        []
      ).title
    ).toBe(expected);
  });

  it("includes the first Boolean report in direct and grouped trigger references", () => {
    const first = { ...on, previous_comparisons: [] };
    const source = {
      kind: "trigger" as const,
      id: "source",
      trigger_ids: [first.id],
    };
    const expected =
      "started by Deck reports for the first time or its whole State changes · value = true";
    expect(words.conditionCard(source, [], [first]).subject).toBe(expected);
    expect(
      words.conditionCard(
        {
          kind: "all",
          id: "group",
          children: [state, { ...source, trigger_ids: [first.id, "press"] }],
        },
        [],
        [
          first,
          {
            id: "press",
            kind: "entity_event",
            entity_id: "button",
            event_name: "double_press",
          },
        ]
      ).subject
    ).toBe(
      `Deck is on (reading at most 1 minute old) and (${expected} or Hall button sends “Double press”)`
    );
  });

  it("keeps trigger keywords and entity labels in nested flow conditions", () => {
    const range = {
      ...on,
      entity_id: "fahrenheit",
      comparisons: [comparison("lt", 25_000), comparison("gt", 0)],
      previous_comparisons: [comparison("gte", 25_000)],
    };
    const summary = words.conditionCard(
      {
        kind: "all",
        id: "group",
        children: [
          state,
          { kind: "trigger", id: "source", trigger_ids: [range.id] },
        ],
      },
      [],
      [range]
    );
    expect(summary.subject).toBe(
      "Deck is on (reading at most 1 minute old) and started by Kitchen reports a change to the whole State · value < 77 °F and value > 32 °F · previously value ≥ 77 °F"
    );
    expect(
      summary.parts?.flatMap(({ part }) =>
        typeof part !== "string" && "keyword" in part ? [part.keyword] : []
      )
    ).toStrictEqual(["and", "started by", "and", "previously"]);
    expect(summary.parts).toContainEqual({
      part: { entity: "fahrenheit" },
      text: "Kitchen",
    });
  });

  it("hides missing trigger IDs only in names-only conditions", () => {
    const condition: AutomationBranchCondition = {
      kind: "all",
      id: "group",
      children: [
        state,
        { kind: "trigger", id: "source", trigger_ids: [on.id, "missing"] },
      ],
    };
    expect(words.conditionCard(condition, [], [on]).subject).toBe(
      "Deck is on (reading at most 1 minute old) and (started by deck-on or missing)"
    );
    expect(
      flowSummaries(facts, "names").conditionCard(condition, [], [on]).subject
    ).toBe(
      "Deck is on (reading at most 1 minute old) and (started by an unavailable trigger)"
    );
  });

  it("retains freshness and grouped trigger references", () => {
    expect(words.conditionCard(state, [], [])).toStrictEqual({
      subject: "Deck",
      detail: "is on (reading at most 1 minute old)",
      parts: [
        { part: { entity: "deck" }, text: "Deck" },
        { part: " ", text: " " },
        {
          part: "is on (reading at most 1 minute old)",
          text: "is on (reading at most 1 minute old)",
        },
      ],
    });
    expect(
      words.conditionCard(
        {
          kind: "all",
          id: "group",
          children: [
            state,
            { kind: "trigger", id: "source", trigger_ids: [on.id] },
          ],
        },
        [],
        [on]
      ).subject
    ).toBe(
      "Deck is on (reading at most 1 minute old) and started by Deck turns on"
    );
  });

  it("keeps the ID or placeholder when duplicate entities lack a device name", () => {
    const ambiguous = {
      ...facts,
      entities: [facts.entities[0], { ...facts.entities[0], id: "second" }],
    };
    expect(flowSummaries(ambiguous).triggerCard(on).subject).toBe(
      "Deck (deck)"
    );
    expect(flowSummaries(ambiguous, "names").triggerCard(on).subject).toBe(
      "Deck (Device)"
    );
  });

  it("uses a device name to distinguish identically named entities", () => {
    const duplicate = flowSummaries({
      ...facts,
      entities: [
        { ...facts.entities[0], device_id: "lamp" },
        { ...facts.entities[0], id: "second" },
      ],
      devices: [
        {
          id: "lamp",
          name: "Lamp",
          kind: "light",
          adapter_name: "Lamp",
          name_override: null,
        },
      ],
    });
    expect(duplicate.conditionCard(state, [], []).subject).toBe("Lamp (Deck)");
    expect(duplicate.triggerCard(on).subject).toBe("Lamp (Deck)");
    expect(
      panelTitle(
        { kind: "admission", condition: state, path: ["conditions"] },
        duplicate,
        []
      ).title
    ).toBe("Lamp (Deck) is on (reading at most 1 minute old)");
  });
});

describe("actions and data", () => {
  it("points to the inspector instead of displaying a rounded JSON integer", () => {
    const assignments = JSON.parse('{"large":9007199254740993,"small":35}');
    expect(
      words.stepCard({ id: "remember", kind: "set_variables", assignments })
        .subject
    ).toBe("large = See exact value in inspector\nsmall = 35");

    const threshold = comparison("gt", assignments.large);
    expect(
      words.triggerCard({
        ...on,
        entity_id: "temp",
        comparisons: [threshold],
        previous_comparisons: [],
      }).detail
    ).toBe(
      "reports for the first time or its whole State changes · value > See exact value in inspector"
    );
    expect(
      words.conditionCard(
        { id: "large", kind: "entity_state", entity_id: "temp", ...threshold },
        [],
        []
      ).detail
    ).toBe("value > See exact value in inspector");
  });

  it("separates the target from the entire action without changing inspector copy", () => {
    const command = {
      id: "set",
      kind: "command" as const,
      operation: "set",
      entity_id: "level",
      parameters: { value: 35 },
    };
    expect(words.stepCard(command)).toStrictEqual({
      subject: "Patio",
      detail: "Set brightness to 35 %",
    });
    expect(words.step(command)).toBe("Set Patio to 35 %");
    expect(words.stepCard({ ...command, entity_id: "missing" })).toStrictEqual({
      subject: "missing",
      code: true,
      detail: "Unknown entity · set",
    });
  });

  it.each([
    {
      operation: "set_volume",
      parameters: { percent: 35 },
      detail: "Set volume to 35 %",
      title: "Set the volume of Speaker to 35 %",
    },
    {
      operation: "next_track",
      parameters: {},
      detail: "Skip to the next track",
      title: "Skip to the next track on Speaker",
    },
  ])("keeps the preposition in the $operation sentence only", (example) => {
    const media = flowSummaries({
      ...facts,
      entities: [
        fixtureEntity(1, {
          id: "speaker",
          name: "Speaker",
          type: "hearth.mediaplayer/v1",
        }),
      ],
    });
    const command = {
      kind: "command" as const,
      id: "play",
      entity_id: "speaker",
      operation: example.operation,
      parameters: example.parameters,
    };
    expect(media.stepCard(command)).toStrictEqual({
      subject: "Speaker",
      detail: example.detail,
    });
    expect(media.step(command)).toBe(example.title);
  });

  it("qualifies duplicate destinations in both the card and sentence", () => {
    const duplicate = flowSummaries({
      ...facts,
      destinations: [...facts.destinations, { id: "other", name: "Family" }],
    });
    const notify = {
      id: "notify",
      kind: "notification" as const,
      destination_id: "family",
      title: "Lights",
      message: "Still on",
    };
    expect(duplicate.stepCard(notify).subject).toBe("Family (family)");
    expect(duplicate.step(notify)).toBe("Tell Family (family): “Still on”");
  });

  it("shows the duration, destination and child completion policy", () => {
    expect(
      words.stepCard({ id: "wait", kind: "delay", duration_ms: 10_000 })
    ).toStrictEqual({
      subject: "10 seconds",
    });
    const notify = {
      id: "notify",
      kind: "notification" as const,
      title: "Lights",
      destination_id: "family",
    };
    expect(words.stepCard({ ...notify, message: "Still on" })).toStrictEqual({
      subject: "Family",
      detail: "Still on",
    });
    expect(
      words.stepCard({ ...notify, message_expr: "vars.text" }).detail
    ).toBe("Message from vars.text");
    expect(
      words.stepCard({
        id: "run",
        kind: "sub_automation",
        automation_id: "close",
      })
    ).toStrictEqual({
      subject: "Close the house",
      detail: "Waits for success",
    });
  });

  it("distinguishes literals from expressions and keeps arguments private", () => {
    expect(
      words.stepCard({
        kind: "set_variables",
        id: "assign",
        assignments: { level: 35, name: "vars.lastLevel", enabled: false },
        assignments_expr: { previous: "vars.lastLevel" },
      })
    ).toStrictEqual({
      subject:
        'level = 35\nname = "vars.lastLevel"\nenabled = false\nprevious = vars.lastLevel',
      code: true,
    });
    expect(
      words.stepCard({
        kind: "function",
        id: "adjust",
        adapter_id: "adapter",
        contract_fingerprint: "fingerprint",
        function_key: "adjust_brightness",
        arguments: { token: "private", level: 35 },
      })
    ).toStrictEqual({
      subject: "adjust_brightness",
      code: true,
      detail: "2 arguments",
    });
  });

  it.each([
    ["/position", "Position"],
    ["/missing_field", "Unavailable reading"],
    ["", "Whole state"],
  ])("summarizes a read of %s without exposing its path", (pointer, detail) => {
    expect(
      words.stepCard({
        kind: "read_state",
        id: "read",
        entity_id: "garage",
        value_pointer: pointer,
      })
    ).toStrictEqual({ subject: "Garage", detail });
  });
});
