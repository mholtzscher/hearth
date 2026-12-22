import { editJsonSource, jsonSourceAt } from "../../api/automation-json";
import type { AutomationComparison, Entity } from "../../api/types";
import type { FlowFacts } from "./flow/flow-facts";
import {
  canonicalNumber,
  compatible,
  displayNumber,
  eventSource,
  hasReadings,
  sameNumber,
  triggerReadings,
} from "./reading-values";
import type { Reading } from "./reading-values";

export interface PredicateDraft {
  pointer?: string;
  operator?: AutomationComparison["operator"];
  operandSource?: string;
  /** Uncommitted display text; only operandSource can enter the definition. */
  operandText?: string;
}
export interface Selection {
  deviceId?: string;
  entityId?: string;
}

export interface Invalid {
  ok: false;
  field: string;
  message: string;
}

export const invalid = (field: string, message: string): Invalid => ({
  ok: false,
  field,
  message,
});

type SourceKind = "entity_event" | "observation" | "stage";

export const triggerEntities = (facts: FlowFacts, kind: SourceKind) =>
  facts.entities.filter(kind === "entity_event" ? eventSource : hasReadings);

export const selectedEntity = (facts: FlowFacts, selection: Selection) =>
  facts.devices.some((device) => device.id === selection.deviceId)
    ? facts.entities.find(
        (entity) =>
          entity.id === selection.entityId &&
          entity.device_id === selection.deviceId
      )
    : undefined;

export const availableEntity = (facts: FlowFacts, id: string) => {
  const entity = facts.entities.find((item) => item.id === id);
  return entity &&
    facts.devices.some((device) => device.id === entity.device_id)
    ? entity
    : undefined;
};

export const resolveSource = (
  draft: Selection & { kind: SourceKind },
  facts: FlowFacts
): Entity | Invalid => {
  const eligible = triggerEntities(facts, draft.kind);
  if (!eligible.length) {
    return invalid(
      "deviceId",
      draft.kind === "entity_event"
        ? "No devices provide events."
        : "No devices provide readings."
    );
  }
  if (!facts.devices.some((device) => device.id === draft.deviceId)) {
    return invalid("deviceId", "Choose an available device.");
  }
  const entity = selectedEntity(facts, draft);
  if (!entity || !eligible.includes(entity)) {
    return invalid("entityId", "Choose an available Entity on this device.");
  }
  return entity;
};

export const exactOperand = (reading: Reading, test: PredicateDraft) => {
  const { operandSource, operator } = test;
  if (!operator || operandSource === undefined) {
    return false;
  }
  try {
    const operand: unknown = JSON.parse(operandSource);
    const comparison = { operator, operand, value_pointer: reading.path };
    if (!compatible(reading, comparison, operandSource)) {
      return false;
    }
    if (!reading.quantity) {
      return true;
    }
    const shown = displayNumber(operandSource, reading.quantity);
    const canonical = canonicalNumber(shown, reading);
    return canonical !== undefined && sameNumber(canonical, operandSource);
  } catch {
    return false;
  }
};

export const readingAt = (entity: Entity | undefined, test: PredicateDraft) =>
  triggerReadings(entity).find((item) => item.path === test.pointer);

export const supportedPredicate = (entity: Entity, test: PredicateDraft) => {
  const reading = readingAt(entity, test);
  return Boolean(reading && exactOperand(reading, test));
};

export type Group = "comparisons" | "previous_comparisons";

export const predicateAt = (
  source: string,
  group: Group,
  index: number,
  comparison: AutomationComparison
): PredicateDraft => ({
  pointer: comparison.value_pointer,
  operator: comparison.operator,
  operandSource: jsonSourceAt(source, [group, index, "operand"]),
});

export const predicateError = (
  entity: Entity,
  test: PredicateDraft
): Invalid | undefined => {
  const reading = readingAt(entity, test);
  if (!reading) {
    return invalid("pointer", "Choose an available reading.");
  }
  if (!test.operator) {
    return invalid("operator", "Choose how to compare the reading.");
  }
  if (!exactOperand(reading, test)) {
    return invalid(
      "operandSource",
      "Enter an exact, supported value for this reading."
    );
  }
};

const sameScalar = (original: string, next: string) => {
  if (original === next) {
    return true;
  }
  if (original.startsWith('"') && next.startsWith('"')) {
    return JSON.parse(original) === JSON.parse(next);
  }
  return sameNumber(original, next);
};

// Both editors patch supported comparisons one scalar at a time. Equivalent
// strings and numbers keep their original escapes and decimal spelling.
export const patchPredicate = (
  original: string | undefined,
  test: PredicateDraft
) => {
  let source = original ?? "{}";
  for (const [field, raw] of [
    ["value_pointer", JSON.stringify(test.pointer)],
    ["operator", JSON.stringify(test.operator)],
    ["operand", test.operandSource],
  ] as const) {
    if (raw === undefined) {
      throw new Error("Complete each comparison with a supported value.");
    }
    if (!original || !sameScalar(jsonSourceAt(original, [field]), raw)) {
      source = editJsonSource(source, [field], raw);
    }
  }
  return source;
};
