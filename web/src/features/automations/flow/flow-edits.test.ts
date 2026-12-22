// @vitest-environment node
import { describe, expect, it } from "vitest";

import type { Entity } from "../../../api/types";
import { readAutomationDocument } from "../document";
import type { AutomationDocument } from "../document";
import {
  addOnlyIf,
  addSide,
  conditionStart,
  canStart,
  deleteStep,
  insertStep,
  moveStep,
  movesSomewhere,
  moveStepTo,
  replaceAt,
} from "./flow-edits";
import type { EditContext } from "./flow-edits";

const entity = (id: string, type: string) =>
  ({ id, type: `hearth.${type}/v1`, support: {} }) as Entity;
const lamp = entity("ent_lamp", "power");
const sensor = entity("ent_temperature", "temperature");
const ctx: EditContext = {
  readEntityId: lamp.id,
  ...conditionStart([sensor, lamp]),
  command: {
    entityId: "ent_lamp",
    operation: "set",
    parameters: { value: true },
  },
  destinationId: "ndst_01920000-0000-7000-8000-000000000003",
};
const wait = (id: string) => `{"id":"${id}","kind":"delay","duration_ms":1000}`;
const check = (id: string, then: string[], otherwise?: string[]) =>
  `{"id":"${id}","kind":"if","conditions":{"id":"${id}-c","kind":"expression","expr":"true"},"then":[${then.join(",")}]${otherwise ? `,"else":[${otherwise.join(",")}]` : ""}}`;
const automation = (steps: string[]) =>
  readAutomationDocument(
    `{"name":"Edits","enabled":false,"triggers":[],"steps":[${steps.join(",")}]}`
  );
const ids = (document: AutomationDocument) =>
  JSON.stringify(document.definition.steps, (key, value: unknown) =>
    key === "conditions" || key === "duration_ms" || key === "kind"
      ? undefined
      : value
  );

describe("flow edits", () => {
  it("offers an Action only with an Entity that takes Commands", () => {
    // A sensor-only household: Conditions can still name the sensor.
    const sensorsOnly = conditionStart([sensor]);
    expect(canStart("command", sensorsOnly)).toBeFalsy();
    expect(canStart("if", sensorsOnly)).toBeTruthy();
    expect(canStart("command", ctx)).toBeTruthy();
    expect(
      addOnlyIf(automation([wait("a")]), sensorsOnly).definition.conditions
    ).toMatchObject({
      entity_id: sensor.id,
      value_pointer: "",
      operand: 0,
    });
    expect(
      addOnlyIf(automation([wait("a")]), ctx).definition.conditions
    ).toMatchObject({
      entity_id: lamp.id,
      value_pointer: "",
      operand: true,
    });
  });

  it("uses the cover's numeric position in new checks and choices", () => {
    const start = conditionStart([
      entity("event", "unknown"),
      entity("garage", "cover"),
    ]);
    const expected = {
      kind: "entity_state",
      entity_id: "garage",
      value_pointer: "/position",
      operator: "eq",
      operand: 0,
    };
    const at = { path: ["steps"], index: 0 };
    const initial = addOnlyIf(automation([wait("a")]), start);
    const checkDoc = insertStep(initial, at, "if", start).document;
    const choose = insertStep(checkDoc, at, "choose", start).document;
    const result = addSide(choose, ["steps", 0], "branch", start);
    expect(result.definition.conditions).toMatchObject(expected);
    expect(result.definition.steps[1]).toMatchObject({ conditions: expected });
    expect(result.definition.steps[0]).toMatchObject({
      branches: [{ conditions: expected }, { conditions: expected }],
    });
  });

  it("starts date and time conditions without a usable reading", () => {
    const none = conditionStart([entity("event", "unknown")]);
    expect(canStart("if", none)).toBeTruthy();
    expect(canStart("choose", none)).toBeTruthy();
    const doc = addOnlyIf(automation([wait("a")]), none);
    const expected = {
      kind: "date_time",
      time: { start: "09:00", end: "17:00" },
    };
    const at = { path: ["steps"], index: 0 };
    const checkDoc = insertStep(doc, at, "if", none).document;
    const choose = insertStep(checkDoc, at, "choose", none).document;
    const result = addSide(choose, ["steps", 0], "branch", none);
    expect(result.definition.conditions).toMatchObject(expected);
    expect(result.definition.steps[1]).toMatchObject({ conditions: expected });
    expect(result.definition.steps[0]).toMatchObject({
      branches: [{ conditions: expected }, { conditions: expected }],
    });
  });

  it("starts a State read only with a reading and can assign variables without Devices", () => {
    const at = { path: ["steps"], index: 0 };
    const doc = automation([wait("a")]);
    expect(canStart("read_state", {})).toBeFalsy();
    expect(canStart("set_variables", {})).toBeTruthy();
    expect(
      insertStep(doc, at, "set_variables", {}).document.definition.steps[0]
    ).toMatchObject({ assignments: { value_1: null } });
    expect(
      insertStep(doc, at, "read_state", ctx).document.definition.steps[0]
    ).toMatchObject({ entity_id: lamp.id, value_pointer: "" });
  });

  it("moves a Step into another sequence", () => {
    const document = automation([wait("a"), check("c", [wait("b")])]);
    const moved = moveStepTo(document, ["steps", 0], {
      path: ["steps", 1, "then"],
      index: 1,
    });
    expect(moved.definition.steps.map((step) => step.id)).toStrictEqual(["c"]);
    expect(ids(moved)).toContain('"then":[{"id":"b"},{"id":"a"}]');
  });

  it("moves a check with every Step inside it", () => {
    const document = automation([check("c", [wait("b")]), wait("a")]);
    const moved = moveStepTo(document, ["steps", 0], {
      path: ["steps"],
      index: 2,
    });
    expect(moved.definition.steps.map((step) => step.id)).toStrictEqual([
      "a",
      "c",
    ]);
    expect(ids(moved)).toContain('"then":[{"id":"b"}]');
  });

  it("keeps exact numbers when a Step is dragged", () => {
    const assign =
      '{"id":"v","kind":"set_variables","assignments":{"large":9007199254740993}}';
    const document = automation([wait("a"), check("c", [wait("b")]), assign]);
    const moved = moveStepTo(document, ["steps", 2], {
      path: ["steps", 1, "then"],
      index: 0,
    });
    expect(moved.source).toContain("9007199254740993");
    expect(moved.definition.steps.map((step) => step.id)).toStrictEqual([
      "a",
      "c",
    ]);
  });

  it("moves a Step later in its own sequence", () => {
    const document = automation([wait("a"), wait("b"), wait("c")]);
    const moved = moveStepTo(document, ["steps", 0], {
      path: ["steps"],
      index: 2,
    });
    expect(moved.definition.steps.map((step) => step.id)).toStrictEqual([
      "b",
      "a",
      "c",
    ]);
  });

  it("leaves the definition alone when a Step can't move further", () => {
    const document = automation([wait("a"), wait("b")]);
    expect(moveStep(document, ["steps", 1], 1)).toBe(document);
    expect(moveStep(document, ["steps", 0], -1)).toBe(document);
  });

  it("creates a missing Else when a Step is dropped on it", () => {
    const document = automation([check("c", [wait("b")]), wait("a")]);
    const moved = moveStepTo(document, ["steps", 1], {
      path: ["steps", 0, "else"],
      index: 0,
      create: true,
    });
    expect(ids(moved)).toContain('"else":[{"id":"a"}]');
  });

  it("removes an Else that a move leaves empty", () => {
    const document = automation([
      check("c", [wait("b")], [wait("e")]),
      wait("a"),
    ]);
    const moved = moveStepTo(document, ["steps", 0, "else", 0], {
      path: ["steps"],
      index: 2,
    });
    expect(ids(moved)).not.toContain("else");
    expect(moved.definition.steps.map((step) => step.id)).toStrictEqual([
      "c",
      "a",
      "e",
    ]);
  });

  it("removes an emptied Else when its Step moves before the check", () => {
    const document = automation([check("c", [wait("b")], [wait("e")])]);
    const moved = moveStepTo(document, ["steps", 0, "else", 0], {
      path: ["steps"],
      index: 0,
    });
    expect(ids(moved)).not.toContain("else");
    expect(moved.definition.steps.map((step) => step.id)).toStrictEqual([
      "e",
      "c",
    ]);
  });

  it("refuses to leave a Yes side empty", () => {
    const document = automation([check("c", [wait("b")]), wait("a")]);
    expect(() =>
      moveStepTo(document, ["steps", 0, "then", 0], {
        path: ["steps"],
        index: 2,
      })
    ).toThrow(/at least one Step/u);
  });

  it("never drops a check into itself or into the gaps beside it", () => {
    const from = ["steps", 1];
    expect(
      movesSomewhere(from, { path: ["steps", 1, "then"], index: 0 })
    ).toBeFalsy();
    expect(movesSomewhere(from, { path: ["steps"], index: 1 })).toBeFalsy();
    expect(movesSomewhere(from, { path: ["steps"], index: 2 })).toBeFalsy();
    expect(movesSomewhere(from, { path: ["steps"], index: 0 })).toBeTruthy();
  });

  it("inserts, deletes and adds sides with documents Core accepts", () => {
    const insertAll = (start: AutomationDocument) => {
      let current = start;
      for (const kind of [
        "command",
        "delay",
        "notification",
        "set_variables",
        "read_state",
        "if",
        "choose",
      ] as const) {
        current = insertStep(
          current,
          { path: ["steps"], index: 0 },
          kind,
          ctx
        ).document;
      }
      return current;
    };
    let document = insertAll(automation([wait("a")]));
    expect(document.definition.steps.map((step) => step.kind)).toStrictEqual([
      "choose",
      "if",
      "read_state",
      "set_variables",
      "notification",
      "delay",
      "command",
      "delay",
    ]);
    const choose = document.definition.steps.findIndex(
      (step) => step.kind === "choose"
    );
    document = addSide(document, ["steps", choose], "branch", ctx);
    document = addSide(document, ["steps", choose], "default", ctx);
    document = replaceAt(document, ["steps", choose, "branches", 1], undefined);
    expect(() => readAutomationDocument(document.source)).not.toThrow();
    const before = document.definition.steps.length;
    document = deleteStep(document, ["steps", 0]);
    expect(document.definition.steps).toHaveLength(before - 1);
  });

  it("refuses to delete the only Step of a Yes side, and removes an only Else Step's side", () => {
    const document = automation([check("c", [wait("b")], [wait("e")])]);
    expect(() => deleteStep(document, ["steps", 0, "then", 0])).toThrow(
      /at least one Step/u
    );
    expect(ids(deleteStep(document, ["steps", 0, "else", 0]))).not.toContain(
      "else"
    );
  });
});
