// @vitest-environment node
import { describe, expect, it } from "vitest";

import type { Entity } from "../../../api/types";
import { commandStart } from "./flow-facts";

const entity = (
  id: string,
  type: string,
  operations: Record<string, unknown>
): Entity =>
  ({
    id,
    type: `hearth.${type}/v1`,
    name: id,
    support: { operations },
  }) as unknown as Entity;

describe("a new Action's Command", () => {
  it("starts on a power Entity, switched on", () => {
    expect(
      commandStart([
        entity("lock", "lock", { set: {} }),
        entity("lamp", "power", { set: {} }),
      ])
    ).toStrictEqual({
      entityId: "lamp",
      operation: "set",
      parameters: { value: true },
    });
  });

  it("takes an Operation with no parameters, such as a cover's stop", () => {
    expect(
      commandStart([entity("blind", "cover", { set: {}, stop: {} })])
    ).toStrictEqual({ entityId: "blind", operation: "stop", parameters: {} });
  });

  it("offers none where every value depends on the device", () => {
    // A thermostat's modes and temperatures come from its own support.
    expect(
      commandStart([
        entity("thermostat", "thermostat", {
          set_mode: {},
          set_target: {},
        }),
        entity("level", "numericsetting", { set: {} }),
        entity("temperature", "temperature", {}),
      ])
    ).toBeUndefined();
  });
});
