import type { AutomationComparison, Entity } from "../../api/types";
import {
  isQuantityField,
  pointer,
  resolveQuantity,
  stateFields,
} from "../views/bindings/state-fields";
import type { QuantityField, StateField } from "../views/bindings/state-fields";
import { unitConversion } from "../views/bindings/unit-conversion";
import type { Affine } from "../views/bindings/unit-conversion";
import { stateWords } from "../views/bindings/words";

export const words = (name: string) =>
  name.charAt(0).toUpperCase() + name.slice(1).replaceAll("_", " ");

const supportList = (entity: Entity, path: string): string[] | undefined => {
  try {
    const values = pointer(entity.support, path);
    return Array.isArray(values)
      ? values.filter((item): item is string => typeof item === "string")
      : undefined;
  } catch {
    return undefined;
  }
};

export const supportedNames = (entity: Entity, path: string): string[] =>
  supportList(entity, path) ?? [];

export const eventSource = (entity: Entity) =>
  entity.type === "hearth.enumevent/v1";

const eventSlug = /^[a-z0-9][a-z0-9_-]{0,62}$/u;

export const eventNames = (entity: Entity): readonly string[] | undefined => {
  if (!eventSource(entity)) {
    return;
  }
  try {
    const names = pointer(entity.support, "/events/names");
    if (
      Array.isArray(names) &&
      names.length <= 64 &&
      new Set(names).size === names.length &&
      names.every((name) => typeof name === "string" && eventSlug.test(name))
    ) {
      return names;
    }
  } catch {
    return undefined;
  }
};

interface Quantity extends Affine {
  unit: string;
  label: string;
  minimum?: number;
  maximum?: number;
}

const bounds = (field: QuantityField, entity: Entity) => {
  const { range } = field.quantity;
  if (!range) {
    return {};
  }
  const resolve = (bound: typeof range.minimum) => {
    const value =
      typeof bound === "number" ? bound : pointer(entity.support, bound.path);
    return typeof value === "number" ? value : undefined;
  };
  return { minimum: resolve(range.minimum), maximum: resolve(range.maximum) };
};

const quantityFor = (
  entity: Entity,
  path: string,
  field: QuantityField
): Quantity | undefined => {
  try {
    const { unit } = resolveQuantity(field, entity.support);
    const shown = entity.quantities?.[path];
    const display = shown?.unit ?? (unit === "mCel" ? "Cel" : unit);
    const conversion = unitConversion(unit, display);
    if (!conversion) {
      return;
    }
    const label =
      shown?.label ?? { Cel: "°C", "1": "", deg: "°" }[display] ?? display;
    return { ...conversion, unit, label, ...bounds(field, entity) };
  } catch {
    return undefined;
  }
};

const supportPaths = new Map([
  ["hearth.enumsetting/v1", "/state/choices"],
  ["hearth.numericsetting/v1/choice", "/state/choices"],
  ["hearth.thermostat/v1/mode", "/state/modes"],
  ["hearth.thermostat/v1/fan_mode", "/state/fan_modes"],
]);
const choicesFor = (entity: Entity, path: string, field: StateField) => {
  if (field.value_type === "boolean") {
    return [true, false];
  }
  if (field.value_type !== "string") {
    return;
  }
  if (
    entity.type === "hearth.numericsetting/v1" &&
    path === "/mode" &&
    supportList(entity, "/state/choices")?.length === 0
  ) {
    return field.enum?.filter((value) => value !== "choice");
  }
  const supportPath = supportPaths.get(entity.type + path);
  const supported = supportPath ? supportList(entity, supportPath) : undefined;
  if (supported) {
    return supported.filter(
      (value) => !field.enum || field.enum.includes(value)
    );
  }
  return field.enum;
};

export interface Reading {
  path: string;
  label: string;
  field: StateField;
  quantity?: Quantity;
  options?: { value: string | boolean; label: string }[];
}

export const hasReadings = (entity: Entity) =>
  Object.hasOwn(stateFields, entity.type) &&
  Object.entries(stateFields[entity.type]).some(
    ([path, field]) => choicesFor(entity, path, field)?.length !== 0
  );

export const readingsFor = (entity: Entity | undefined): Reading[] => {
  if (!entity || !Object.hasOwn(stateFields, entity.type)) {
    return [];
  }
  const state = entity.state?.value;
  const priority = (reading: Reading) => {
    const reported =
      state !== null &&
      typeof state === "object" &&
      Object.hasOwn(state, reading.path.slice(1));
    return (
      (reported ? 4 : 0) +
      (reading.field.presence === "always" ? 2 : 0) +
      Number(reading.path === "/position")
    );
  };
  return Object.entries(stateFields[entity.type])
    .map(([path, field]) => {
      const source = {
        entity_type: entity.type,
        entity_id: entity.id,
        field: path,
      };
      const options = choicesFor(entity, path, field)?.map((value) => {
        const label = stateWords(value, source) ?? String(value);
        return {
          value,
          label:
            field.value_type === "string" && field.enum ? words(label) : label,
        };
      });
      return {
        path,
        field,
        options,
        label: path ? words(path.slice(1)) : "Value",
        quantity: isQuantityField(field)
          ? quantityFor(entity, path, field)
          : undefined,
      };
    })
    .filter((reading) => reading.options?.length !== 0)
    .toSorted((a, b) => priority(b) - priority(a));
};

// Conditions can show a saved free-form value without support. A new Trigger
// must not treat a missing choices list as permission to enter arbitrary text.
export const triggerReadings = (entity: Entity | undefined) =>
  readingsFor(entity).filter((reading) => {
    if (isQuantityField(reading.field)) {
      return Boolean(reading.quantity);
    }
    const path = entity && supportPaths.get(entity.type + reading.path);
    if (!entity || !path) {
      return true;
    }
    try {
      const choices = pointer(entity.support, path);
      return (
        Array.isArray(choices) &&
        choices.every((choice) => typeof choice === "string")
      );
    } catch {
      return false;
    }
  });

export const defaultComparison = (reading: Reading): AutomationComparison => {
  const { field, options, quantity } = reading;
  let operand: unknown = options?.[0]?.value ?? "";
  if (isQuantityField(field)) {
    operand = quantity?.minimum ?? Math.min(0, quantity?.maximum ?? 0);
  }
  return { value_pointer: reading.path, operator: "eq", operand };
};

type Ratio = readonly [bigint, bigint];
const decimal =
  /^(?<whole>-?(?:0|[1-9]\d*))(?:\.(?<tail>\d+))?(?:[eE](?<exponent>[+-]?\d+))?$/u;

const fraction = (text: string): Ratio | undefined => {
  const match = decimal.exec(text)?.groups;
  if (!match) {
    return;
  }
  const { whole, tail = "", exponent = "0" } = match;
  const places = tail.length - Number(exponent);
  // Bound expansion of scientific notation; larger tokens stay in JSON.
  if (Math.abs(places) > 1024) {
    return;
  }
  const digits = BigInt(whole + tail);
  return places < 0
    ? [digits * 10n ** BigInt(-places), 1n]
    : [digits, 10n ** BigInt(places)];
};

// Only factors of 2 and 5 can be written as a terminating decimal.
const decimalText = (
  numerator: bigint,
  denominator: bigint
): string | undefined => {
  let divisor = denominator;
  let places = 0;
  while (divisor % 2n === 0n || divisor % 5n === 0n) {
    divisor /= divisor % 2n === 0n ? 2n : 5n;
    places += 1;
  }
  if (numerator % divisor !== 0n) {
    return;
  }
  if (numerator % denominator === 0n) {
    return String(numerator / denominator);
  }
  const magnitude = numerator < 0n ? -numerator : numerator;
  const digits = String(
    (magnitude * 10n ** BigInt(places)) / denominator
  ).padStart(places + 1, "0");
  return `${numerator < 0n ? "-" : ""}${digits.slice(0, -places)}.${digits.slice(-places).replace(/0+$/u, "")}`;
};

// The three recurring scales in unit-conversion need their defining ratios,
// not the nearest floating-point representation of the quotient.
const recurringScales = new Map<number, Ratio>([
  [3600 / 1609.344, [3_600_000n, 1_609_344n]],
  [1 / 33.863788, [1_000_000n, 33_863_788n]],
  [1 / 25.4, [10n, 254n]],
]);

const convert = (text: string, quantity: Quantity, inverse: boolean) => {
  const input = fraction(text);
  const scale =
    recurringScales.get(quantity.scale) ?? fraction(String(quantity.scale));
  if (!input || !scale || !Number.isInteger(quantity.offset)) {
    return;
  }
  const [n, d] = input;
  const [factor, divisor] = scale;
  const shift = BigInt(quantity.offset) * d;
  return inverse
    ? decimalText((n - shift) * divisor, d * factor)
    : decimalText(n * factor + shift * divisor, d * divisor);
};

const identity = (quantity: Quantity) =>
  quantity.scale === 1 && quantity.offset === 0;

// An empty result means only the original JSON can express this threshold.
export const displayNumber = (source: string, quantity: Quantity): string =>
  identity(quantity) ? source : (convert(source, quantity, false) ?? "");

const compareBound = (value: Ratio, bound: number) => {
  const limit = fraction(String(bound));
  if (!limit) {
    return;
  }
  return value[0] * limit[1] - limit[0] * value[1];
};

export const sameNumber = (left: string, right: string) => {
  const a = fraction(left);
  const b = fraction(right);
  return Boolean(a && b && a[0] * b[1] === b[0] * a[1]);
};

const validCanonicalNumber = (raw: string, reading: Reading) => {
  const { quantity, field } = reading;
  if (!quantity) {
    return false;
  }
  if (!raw || !Number.isFinite(Number(raw))) {
    return false;
  }
  const value = fraction(raw);
  if (!value) {
    return false;
  }
  if (
    field.value_type === "integer" &&
    (value[0] % value[1] !== 0n || !Number.isSafeInteger(Number(raw)))
  ) {
    return false;
  }
  const { minimum, maximum } = quantity;
  if (
    (minimum !== undefined && (compareBound(value, minimum) ?? -1n) < 0n) ||
    (maximum !== undefined && (compareBound(value, maximum) ?? 1n) > 0n)
  ) {
    return false;
  }
  return true;
};

export const compatible = (
  reading: Reading,
  comparison: AutomationComparison,
  canonicalSource?: string
) => {
  const { operand, operator } = comparison;
  if (isQuantityField(reading.field)) {
    return (
      typeof operand === "number" &&
      validCanonicalNumber(canonicalSource ?? String(operand), reading)
    );
  }
  if (operator !== "eq" && operator !== "ne") {
    return false;
  }
  return (
    reading.options?.some((option) => option.value === operand) ??
    typeof operand === "string"
  );
};

export const canonicalNumber = (
  text: string,
  reading: Reading
): string | undefined => {
  const { quantity } = reading;
  if (!quantity) {
    return;
  }
  const raw = identity(quantity) ? text : convert(text, quantity, true);
  return raw !== undefined && validCanonicalNumber(raw, reading)
    ? raw
    : undefined;
};
