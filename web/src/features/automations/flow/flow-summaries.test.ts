// @vitest-environment node
import { describe, expect, it } from "vitest";

import { fixtureEntity } from "../../../../.storybook/fixtures";
import { parseAutomationResponse } from "../../../api/automation-json";
import type {
  AutomationBranchCondition,
  AutomationComparison,
  AutomationObservationTrigger,
  AutomationStateCondition,
} from "../../../api/types";
import { flowWords } from "./flow-words";
import type { FlowFacts } from "./flow-words";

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
  ],
  devices: [],
  destinations: [{ id: "family", name: "Family" }],
  automations: [{ id: "close", name: "Close the house" }],
  automationsLoaded: true,
};
const words = flowWords(facts);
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
    ).toBe("reports on");
    expect(
      words.triggerCard({ ...on, dispositions: ["unchanged"] }).detail
    ).toBe(
      "reports an unchanged reading · value = true · previously value = false"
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
    ).toBe("changes and is above 25 °C");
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
        'changes · /level ≥ 10 and /level < 30 · previously /mode ≠ "idle"',
    });
  });

  it("does not infer a crossing from distinct thresholds rounded to one number", () => {
    const { definition } = parseAutomationResponse<{
      definition: { triggers: AutomationObservationTrigger[] };
    }>(`{"definition":{"steps":[],"triggers":[{
      "kind":"observation","id":"warm","entity_id":"temp","dispositions":["applied"],
      "comparisons":[{"value_pointer":"","operator":"gt","operand":1}],
      "previous_comparisons":[{"value_pointer":"","operator":"lte","operand":1.0000000000000001}]
    }]}}`);
    expect(words.triggerCard(definition.triggers[0]).detail).toBe(
      "changes · value > 1 · previously value ≤ 1.0000000000000001"
    );
  });

  it("keeps distinct JSON operands of equal size", () => {
    const { definition } = parseAutomationResponse<{
      definition: { triggers: AutomationObservationTrigger[] };
    }>(`{"definition":{"steps":[],"triggers":[{
      "kind":"observation","id":"change","entity_id":"deck","dispositions":["applied"],
      "comparisons":[{"value_pointer":"","operator":"eq","operand":{"a":[9007199254740993]}}],
      "previous_comparisons":[{"value_pointer":"","operator":"eq","operand":{"a":[9007199254740992]}}]
    }]}}`);
    expect(words.triggerCard(definition.triggers[0]).detail).toBe(
      'changes · value = {"a":[9007199254740993]} · previously value = {"a":[9007199254740992]}'
    );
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
        event_name: "long_press",
      }).detail
    ).toBe("sends “long press”");
    expect(
      words.triggerCard({
        kind: "held_state",
        id: "d",
        entity_id: "deck",
        comparisons: [comparison("eq", true)],
        for_seconds: 120,
      }).detail
    ).toBe("has been on for 2 minutes");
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

  it("keeps only the non-round-tripping leaf exact", () => {
    const { definition } = parseAutomationResponse<{
      definition: { conditions: AutomationBranchCondition };
    }>(`{"definition":{"steps":[],"conditions":{"kind":"all","children":[
      {"kind":"entity_state","entity_id":"deck","value_pointer":"","operator":"eq","operand":true},
      {"kind":"entity_state","entity_id":"temp","value_pointer":"","operator":"gt","operand":1.0000000000000001}
    ]}}}`);
    expect(words.conditionCard(definition.conditions, [], []).subject).toBe(
      "Deck is on and Bedroom temperature value > 1.0000000000000001"
    );
  });

  it("retains freshness and grouped trigger references", () => {
    expect(words.conditionCard(state, [], [])).toStrictEqual({
      subject: "Deck",
      detail: "is on (reading at most 1 minute old)",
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

  it("uses a device name to distinguish identically named entities", () => {
    const duplicate = flowWords({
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
    expect(duplicate.conditionCard(state, [], []).subject).toBe("Deck (Lamp)");
    expect(duplicate.triggerCard(on).subject).toBe("Deck (Lamp)");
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
    ).toBe("changes · value > See exact value in inspector");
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
    expect(
      words.stepCard({
        kind: "read_state",
        id: "read",
        entity_id: "deck",
        value_pointer: "/level",
      })
    ).toStrictEqual({ subject: "Deck", detail: "/level" });
  });
});
