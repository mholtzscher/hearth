import { describe, expect, it } from "vitest";

import type { Entity } from "../../api/types";
import {
  canonicalNumber,
  compatible,
  defaultComparison,
  displayNumber,
  eventNames,
  readingsFor,
} from "./reading-values";

const entity = (type: string, overrides: Partial<Entity> = {}) =>
  ({
    id: "ent_sensor",
    type: `hearth.${type}/v1`,
    support: {},
    ...overrides,
  }) as Entity;

const advertised = (names: string[]) =>
  eventNames(entity("enumevent", { support: { events: { names } } }));

describe("catalog readings", () => {
  it("distinguishes empty event support from duplicate or oversized lists", () => {
    const names = Array.from({ length: 64 }, (_, index) => `press_${index}`);
    expect(advertised([])).toStrictEqual([]);
    expect(advertised(names)).toStrictEqual(names);
    expect(advertised(["press", "press"])).toBeUndefined();
    expect(advertised([...names, "hold"])).toBeUndefined();
  });

  it("distinguishes garage position bounds from the motion enum", () => {
    const [position, motion] = readingsFor(entity("cover"));
    expect(defaultComparison(position)).toStrictEqual({
      value_pointer: "/position",
      operator: "eq",
      operand: 0,
    });
    expect(canonicalNumber("100", position)).toBe("100");
    for (const invalid of ["101", "-1", "0.5", "-", "1."]) {
      expect(canonicalNumber(invalid, position)).toBeUndefined();
    }
    expect(motion.options?.map((item) => item.label)).toStrictEqual([
      "Idle",
      "Opening",
      "Closing",
    ]);
    expect(
      compatible(motion, { ...defaultComparison(motion), operator: "gt" })
    ).toBeFalsy();
  });

  it("uses the household scale and offset without rounding a partial threshold", () => {
    const [temperature] = readingsFor(
      entity("temperature", {
        quantities: { "": { unit: "[degF]", label: "°F", fraction_digits: 1 } },
      })
    );
    expect(temperature.quantity?.label).toBe("°F");
    if (!temperature.quantity) {
      throw new Error("Missing temperature unit");
    }
    expect(displayNumber("20500", temperature.quantity)).toBe("68.9");
    expect(canonicalNumber("68.9", temperature)).toBe("20500");
    expect(canonicalNumber("68.", temperature)).toBeUndefined();
    expect(canonicalNumber("68.1", temperature)).toBeUndefined();
  });

  it("round-trips negative Fahrenheit and rejects almost-integer milli-Celsius", () => {
    const [temperature] = readingsFor(
      entity("temperature", {
        quantities: { "": { unit: "[degF]", label: "°F", fraction_digits: 1 } },
      })
    );
    if (!temperature.quantity) {
      throw new Error("No temperature unit");
    }
    expect(displayNumber("-18000", temperature.quantity)).toBe("-0.4");
    expect(canonicalNumber("-0.4", temperature)).toBe("-18000");
    expect(
      canonicalNumber("-0.4000000000000000001", temperature)
    ).toBeUndefined();
  });

  it("converts decimal operands beyond binary precision without inventing rounded digits", () => {
    const [sensor] = readingsFor(
      entity("numericsensor", {
        support: { state: { unit: "Cel" } },
        quantities: { "": { unit: "[degF]", label: "°F", fraction_digits: 1 } },
      })
    );
    if (!sensor.quantity) {
      throw new Error("No sensor unit");
    }
    const source = "1.234567890123456789";
    const shown = displayNumber(source, sensor.quantity);
    expect(shown).toBe("34.2222222022222222202");
    expect(canonicalNumber(shown, sensor)).toBe(source);
    expect(canonicalNumber("33", sensor)).toBeUndefined();
  });

  it("allows exact conversions through a recurring scale but never rounds an unrepresentable value", () => {
    const [sensor] = readingsFor(
      entity("numericsensor", {
        support: { state: { unit: "mm" } },
        quantities: { "": { unit: "[in_i]", label: "in", fraction_digits: 1 } },
      })
    );
    if (!sensor.quantity) {
      throw new Error("No distance unit");
    }
    expect(displayNumber("25.4", sensor.quantity)).toBe("1");
    expect(displayNumber("1", sensor.quantity)).toBe("");
    expect(canonicalNumber("1e-2", sensor)).toBe("0.254");
  });

  it("omits unsupported settings without mistaking missing support for an empty list", () => {
    const empty = readingsFor(
      entity("numericsetting", {
        support: { state: { choices: [], minimum: 0, maximum: 100 } },
      })
    );
    expect(empty.map((reading) => reading.path)).not.toContain("/choice");
    expect(
      empty
        .find((reading) => reading.path === "/mode")
        ?.options?.map((option) => option.value)
    ).toStrictEqual(["value"]);
    const missing = readingsFor(entity("numericsetting"));
    expect(missing.some((reading) => reading.path === "/choice")).toBeTruthy();
    const thermostat = readingsFor(
      entity("thermostat", {
        support: { state: { modes: ["heat"], fan_modes: [] } },
      })
    );
    expect(
      thermostat.some((reading) => reading.path === "/fan_mode")
    ).toBeFalsy();
    expect(
      thermostat
        .find((reading) => reading.path === "/mode")
        ?.options?.map((option) => option.value)
    ).toStrictEqual(["heat"]);
  });

  it("starts on a reported or required reading rather than absent optional metadata", () => {
    const [withoutState] = readingsFor(entity("mediaplayer"));
    expect(withoutState.field.presence).toBe("always");
    const readings = readingsFor(
      entity("mediaplayer", {
        state: {
          value: { playback: "playing", muted: false },
          observation_id: "one",
          observed_at: "2026-01-02T00:00:00Z",
          adapter_received_at: "2026-01-02T00:00:00Z",
        },
      })
    );
    expect(defaultComparison(readings[0]).value_pointer).toBe("/playback");
    expect(readings.findIndex((item) => item.path === "/muted")).toBeLessThan(
      readings.findIndex((item) => item.path === "/album")
    );
  });

  it("resolves support-backed bounds, choices and unknown types", () => {
    const [numeric] = readingsFor(
      entity("numericsensor", {
        support: { state: { unit: "lx", minimum: 0, maximum: 500 } },
      })
    );
    expect(numeric.quantity?.label).toBe("lx");
    expect(canonicalNumber("501", numeric)).toBeUndefined();
    expect(canonicalNumber("1.234567890123456789", numeric)).toBe(
      "1.234567890123456789"
    );
    const [setting] = readingsFor(
      entity("enumsetting", {
        support: { state: { choices: ["night", "day"] } },
      })
    );
    expect(defaultComparison(setting).operand).toBe("night");
    expect(readingsFor(entity("vendor"))).toStrictEqual([]);
  });
});
