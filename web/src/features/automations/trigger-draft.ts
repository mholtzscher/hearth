import { editJsonSource, jsonSourceAt } from "../../api/automation-json";
import type {
  AutomationComparison,
  AutomationObservationTrigger,
  AutomationTrigger,
  Entity,
} from "../../api/types";
import {
  documentValue,
  editAutomationDocument,
  newDocumentID,
  sequenceDocument,
} from "./document";
import type { AutomationDocument } from "./document";
import type { FlowFacts } from "./flow/flow-facts";
import {
  canonicalNumber,
  compatible,
  displayNumber,
  eventNames,
  eventSource,
  hasReadings,
  sameNumber,
  triggerReadings,
} from "./reading-values";
import type { Reading } from "./reading-values";
import { newSequenceStage } from "./sequence-draft";
import type { SequenceDraft } from "./sequence-draft";
import {
  clock,
  exactSchedule,
  scheduleExpression,
  scheduleParts,
} from "./trigger-schedule-values";
import type { ScheduleDraft } from "./trigger-schedule-values";

export {
  days,
  exactSchedule,
  scheduleExpression,
  scheduleParts,
  scheduleTime,
} from "./trigger-schedule-values";
export type { Day, ScheduleDraft } from "./trigger-schedule-values";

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
export type TriggerDraft =
  | ScheduleDraft
  | SequenceDraft
  | { kind: "advanced"; source: string }
  | DeviceDraft;
export type DeviceDraft =
  | (Selection & { kind: "entity_event"; eventName?: string })
  | (Selection & {
      kind: "observation";
      match?: "first-or-changed" | "report" | "rise" | "fall" | "on" | "off";
      test?: PredicateDraft;
    })
  | (Selection & {
      kind: "held_state";
      test: PredicateDraft;
      amount: string;
      unit: DurationUnit;
    });
interface Invalid {
  ok: false;
  field: string;
  message: string;
}
export type Candidate =
  | Invalid
  | { ok: true; source: string; trigger: AutomationTrigger };

const invalid = (field: string, message: string): Invalid => ({
  ok: false,
  field,
  message,
});

const digits = /^\d+$/u;
const units = { days: 86_400, hours: 3600, minutes: 60, seconds: 1 };
export type DurationUnit = keyof typeof units;

export const durationSeconds = (amount: string, unit: DurationUnit) => {
  if (!digits.test(amount)) {
    return;
  }
  const seconds = Number(amount) * units[unit];
  return seconds >= 1 && seconds <= 2_592_000 ? seconds : undefined;
};

export const durationParts = (seconds: number) => {
  const unit =
    (Object.keys(units) as DurationUnit[]).find(
      (key) => seconds % units[key] === 0
    ) ?? "seconds";
  return { amount: String(seconds / units[unit]), unit };
};

export const convertDuration = (
  amount: string,
  from: DurationUnit,
  to: DurationUnit
): string | undefined => {
  if (!amount) {
    return "";
  }
  const seconds = durationSeconds(amount, from);
  if (seconds !== undefined && seconds % units[to] === 0) {
    return String(seconds / units[to]);
  }
};

export const isSwitch = (entity: Entity) => entity.type === "hearth.power/v1";

export const triggerEntities = (facts: FlowFacts, kind: DeviceDraft["kind"]) =>
  facts.entities.filter(kind === "entity_event" ? eventSource : hasReadings);

const labeledOptions = (items: { id: string; name: string }[]) => {
  const counts = new Map<string, number>();
  for (const { name } of items) {
    counts.set(name, (counts.get(name) ?? 0) + 1);
  }
  return items.map(({ id, name }) => ({
    value: id,
    label: counts.get(name) === 1 ? name : `${name} · ${id}`,
  }));
};

export const sourceOptions = (facts: FlowFacts, draft: DeviceDraft) => {
  const eligible = triggerEntities(facts, draft.kind);
  const ids = new Set(eligible.map((entity) => entity.device_id));
  const devices = facts.devices.filter((device) => ids.has(device.id));
  const channels = eligible.filter(
    (entity) => entity.device_id === draft.deviceId
  );
  const entities = channels.map(({ id, name }) => ({ id, name }));
  if (draft.kind !== "entity_event") {
    for (const [index, item] of entities.entries()) {
      if (
        channels.some(
          (other) => other.id !== item.id && other.name === item.name
        )
      ) {
        const fields = triggerReadings(channels[index])
          .filter((reading) => reading.path)
          .map((reading) => reading.label);
        if (fields.length) {
          item.name += ` · ${fields.join(", ")}`;
        }
      }
    }
  }
  return {
    devices: labeledOptions(devices),
    entities: labeledOptions(entities),
  };
};

const selectedEntity = (facts: FlowFacts, selection: Selection) =>
  facts.devices.some((device) => device.id === selection.deviceId)
    ? facts.entities.find(
        (entity) =>
          entity.id === selection.entityId &&
          entity.device_id === selection.deviceId
      )
    : undefined;

const exactOperand = (reading: Reading, test: PredicateDraft) => {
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

const readingAt = (entity: Entity | undefined, test: PredicateDraft) =>
  triggerReadings(entity).find((item) => item.path === test.pointer);

export const supportedPredicate = (entity: Entity, test: PredicateDraft) => {
  const reading = readingAt(entity, test);
  return Boolean(reading && exactOperand(reading, test));
};

const crossingTest = (
  test: PredicateDraft,
  match: "rise" | "fall"
): PredicateDraft => ({ ...test, operator: match === "rise" ? "gt" : "lt" });

// Keep an unavailable event name visible. For a reading, the caller retains
// the original draft for comparison until the user confirms replacement.
export const retargetTrigger = (
  draft: DeviceDraft,
  facts: FlowFacts,
  entity: Entity
): DeviceDraft => {
  const selection = { deviceId: entity.device_id, entityId: entity.id };
  const next = { ...draft, ...selection };
  if (next.kind === "entity_event") {
    return next;
  }
  if (next.kind === "observation") {
    if (next.match === "on" || next.match === "off") {
      return isSwitch(entity)
        ? next
        : { ...next, match: undefined, test: undefined };
    }
    if (!next.test) {
      return next;
    }
  }
  const test = next.test ?? {};
  const predicate =
    next.kind === "observation" &&
    (next.match === "rise" || next.match === "fall")
      ? crossingTest(test, next.match)
      : test;
  const before = readingAt(selectedEntity(facts, draft), test);
  const after = readingAt(entity, test);
  if (
    before &&
    after &&
    before.field.value_type === after.field.value_type &&
    before.quantity?.unit === after.quantity?.unit &&
    exactOperand(after, predicate)
  ) {
    return next;
  }
  return { ...next, test: {} };
};

type ReadingTrigger = Extract<
  AutomationTrigger,
  { kind: "observation" | "held_state" }
>;
type Group = "comparisons" | "previous_comparisons";

const predicateAt = (
  source: string,
  group: Group,
  index: number,
  comparison: AutomationComparison
): PredicateDraft => ({
  pointer: comparison.value_pointer,
  operator: comparison.operator,
  operandSource: jsonSourceAt(source, [group, index, "operand"]),
});

export const transition = (
  previous: PredicateDraft,
  current: PredicateDraft,
  power: boolean
) => {
  if (previous.pointer !== current.pointer) {
    return;
  }
  if (power && previous.operator === "eq" && current.operator === "eq") {
    if (
      previous.operandSource === "false" &&
      current.operandSource === "true"
    ) {
      return "on";
    }
    if (
      previous.operandSource === "true" &&
      current.operandSource === "false"
    ) {
      return "off";
    }
  }
  if (!sameNumber(previous.operandSource ?? "", current.operandSource ?? "")) {
    return;
  }
  if (previous.operator === "lte" && current.operator === "gt") {
    return "rise";
  }
  if (previous.operator === "gte" && current.operator === "lt") {
    return "fall";
  }
};

const openObservation = (
  trigger: AutomationObservationTrigger,
  source: string,
  entity: Entity,
  test: PredicateDraft | undefined
): TriggerDraft | undefined => {
  const { dispositions, previous_comparisons: previous = [] } = trigger;
  const base = {
    kind: "observation",
    deviceId: entity.device_id,
    entityId: entity.id,
  } as const;
  if (dispositions.length === 2 && !previous.length && test) {
    return { ...base, match: "report", test };
  }
  if (dispositions.length !== 1 || dispositions[0] !== "applied") {
    return;
  }
  if (!(test || previous.length)) {
    return { ...base, match: "first-or-changed" };
  }
  if (previous.length !== 1 || !test) {
    return;
  }
  const prior = predicateAt(source, "previous_comparisons", 0, previous[0]);
  if (!supportedPredicate(entity, prior)) {
    return;
  }
  const match = transition(prior, test, isSwitch(entity));
  if (match === "on" || match === "off") {
    return { ...base, match };
  }
  if (match) {
    return { ...base, match, test };
  }
};

const openSequence = (
  trigger: Extract<AutomationTrigger, { kind: "sequence" }>,
  source: string,
  facts: FlowFacts
): SequenceDraft | undefined => {
  const draft: SequenceDraft = { kind: "sequence", stages: [] };
  if (trigger.within_seconds !== undefined) {
    if (!digits.test(jsonSourceAt(source, ["within_seconds"]))) {
      return;
    }
    draft.within = durationParts(trigger.within_seconds);
  }
  for (const [index, stage] of trigger.stages.entries()) {
    const entity = facts.entities.find((item) => item.id === stage.entity_id);
    const raw = jsonSourceAt(source, ["stages", index]);
    const tests = stage.comparisons.map((comparison, i) =>
      predicateAt(raw, "comparisons", i, comparison)
    );
    if (
      !entity ||
      !facts.devices.some((device) => device.id === entity.device_id) ||
      !hasReadings(entity) ||
      !digits.test(jsonSourceAt(raw, ["for_seconds"])) ||
      !tests.every((test) => supportedPredicate(entity, test))
    ) {
      return;
    }
    draft.stages.push({
      ...newSequenceStage(),
      entityId: entity.id,
      deviceId: entity.device_id,
      ...durationParts(stage.for_seconds),
      test: tests[0],
      additionalTests: tests.slice(1),
    });
  }
  return draft;
};

export const openTrigger = (
  trigger: AutomationTrigger,
  source: string,
  facts: FlowFacts
): TriggerDraft => {
  if (trigger.kind === "cron") {
    return scheduleParts(trigger.expression);
  }
  const advanced = { kind: "advanced", source } as const;
  if (trigger.kind === "sequence") {
    return openSequence(trigger, source, facts) ?? advanced;
  }
  const entity = facts.entities.find((item) => item.id === trigger.entity_id);
  if (
    !entity ||
    !facts.devices.some((device) => device.id === entity.device_id)
  ) {
    return advanced;
  }
  const selection = { deviceId: entity.device_id, entityId: entity.id };
  if (trigger.kind === "entity_event") {
    return eventNames(entity)?.includes(trigger.event_name)
      ? { ...selection, kind: "entity_event", eventName: trigger.event_name }
      : advanced;
  }
  const current = trigger.comparisons ?? [];
  if (!hasReadings(entity) || current.length > 1) {
    return advanced;
  }
  const test = current.length
    ? predicateAt(source, "comparisons", 0, current[0])
    : undefined;
  if (test && !supportedPredicate(entity, test)) {
    return advanced;
  }
  if (trigger.kind === "observation") {
    return openObservation(trigger, source, entity, test) ?? advanced;
  }
  const duration = jsonSourceAt(source, ["for_seconds"]);
  if (!test || !digits.test(duration)) {
    return advanced;
  }
  return {
    ...selection,
    kind: "held_state",
    ...durationParts(trigger.for_seconds),
    test,
  };
};

const eventError = (entity: Entity, name?: string): Invalid | undefined => {
  const names = eventNames(entity);
  if (!names) {
    return invalid(
      "eventName",
      "Event names are missing or malformed. Choose another Entity."
    );
  }
  if (!names.length) {
    return invalid(
      "eventName",
      "This Entity provides no events. Choose another Entity."
    );
  }
  if (!name || !names.includes(name)) {
    return invalid(
      "eventName",
      name
        ? `“${name}” is unavailable. Choose a supported event.`
        : "Choose an event."
    );
  }
};

const predicateError = (
  entity: Entity,
  test: PredicateDraft
): Invalid | undefined => {
  if (!readingAt(entity, test)) {
    return invalid("pointer", "Choose an available reading.");
  }
  if (!test.operator) {
    return invalid("operator", "Choose how to compare the reading.");
  }
  if (!supportedPredicate(entity, test)) {
    return invalid(
      "operandSource",
      "Enter an exact, supported value for this reading."
    );
  }
};

interface Tests {
  current?: PredicateDraft;
  previous?: PredicateDraft;
}

const observationTests = (
  draft: Extract<DeviceDraft, { kind: "observation" }>,
  entity: Entity
): Tests | Invalid => {
  const { match, test } = draft;
  if (!match) {
    return invalid(
      "match",
      "Choose when the reading should start this Automation."
    );
  }
  if (match === "first-or-changed") {
    return {};
  }
  if (match === "on" || match === "off") {
    if (!isSwitch(entity)) {
      return invalid("match", "Choose a power switch for this transition.");
    }
    const power = { pointer: "", operator: "eq" } as const;
    return {
      previous: { ...power, operandSource: String(match === "off") },
      current: { ...power, operandSource: String(match === "on") },
    };
  }
  if (match === "report") {
    return predicateError(entity, test ?? {}) ?? { current: test };
  }
  if (!test || !readingAt(entity, test)?.quantity) {
    return invalid("pointer", "Choose a numeric reading for this crossing.");
  }
  const current = crossingTest(test, match);
  return (
    predicateError(entity, current) ?? {
      current,
      previous: { ...test, operator: match === "rise" ? "lte" : "gte" },
    }
  );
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

const patchGroup = (
  source: string,
  group: Group,
  existing: AutomationComparison[] | undefined,
  test?: PredicateDraft
) => {
  if (!test) {
    return existing?.length
      ? editJsonSource(source, [group], undefined)
      : source;
  }
  const original =
    existing?.length === 1 ? jsonSourceAt(source, [group, 0]) : undefined;
  const value = patchPredicate(original, test);
  if (value === original) {
    return source;
  }
  return editJsonSource(source, [group], `[${value}]`);
};

const observationSource = (
  source: string,
  prior: AutomationObservationTrigger | undefined,
  tests: Tests,
  report: boolean
) => {
  const dispositions = report ? ["applied", "unchanged"] : ["applied"];
  let next = source;
  if (
    !prior ||
    prior.dispositions.length !== dispositions.length ||
    !prior.dispositions.includes("applied")
  ) {
    next = editJsonSource(next, ["dispositions"], JSON.stringify(dispositions));
  }
  next = patchGroup(next, "comparisons", prior?.comparisons, tests.current);
  return patchGroup(
    next,
    "previous_comparisons",
    prior?.previous_comparisons,
    tests.previous
  );
};

const resolveSource = (
  draft: DeviceDraft,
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

const heldSource = (
  draft: Extract<DeviceDraft, { kind: "held_state" }>,
  entity: Entity,
  next: string,
  held?: Extract<AutomationTrigger, { kind: "held_state" }>
): string | Invalid => {
  const error = predicateError(entity, draft.test);
  if (error) {
    return error;
  }
  const seconds = durationSeconds(draft.amount, draft.unit);
  if (seconds === undefined) {
    return invalid(
      "amount",
      "Enter a whole duration from 1 second to 30 days."
    );
  }
  const updated = patchGroup(
    next,
    "comparisons",
    held?.comparisons,
    draft.test
  );
  return held?.for_seconds === seconds &&
    digits.test(jsonSourceAt(updated, ["for_seconds"]))
    ? updated
    : editJsonSource(updated, ["for_seconds"], String(seconds));
};

const deviceSource = (
  draft: DeviceDraft,
  facts: FlowFacts,
  source: string,
  prior?: AutomationTrigger
): string | Invalid => {
  const entity = resolveSource(draft, facts);
  if ("ok" in entity) {
    return entity;
  }
  const next =
    prior && "entity_id" in prior && prior.entity_id === entity.id
      ? source
      : editJsonSource(source, ["entity_id"], JSON.stringify(entity.id));
  if (draft.kind === "entity_event") {
    const issue = eventError(entity, draft.eventName);
    if (issue) {
      return issue;
    }
    return prior?.kind === "entity_event" &&
      prior.event_name === draft.eventName
      ? next
      : editJsonSource(next, ["event_name"], JSON.stringify(draft.eventName));
  }
  if (draft.kind === "observation") {
    const tests = observationTests(draft, entity);
    return "ok" in tests
      ? tests
      : observationSource(
          next,
          prior?.kind === "observation" ? prior : undefined,
          tests,
          draft.match === "report"
        );
  }
  return heldSource(
    draft,
    entity,
    next,
    prior?.kind === "held_state" ? prior : undefined
  );
};

const scheduleSource = (
  draft: ScheduleDraft,
  source: string,
  original?: string
): string | Invalid => {
  if (draft.repeat !== "advanced" && !clock.test(draft.time)) {
    return invalid("time", "Choose a time in the household time zone.");
  }
  const expression = scheduleExpression(draft, original);
  if (expression === undefined) {
    return invalid("days", "Choose at least one day, without duplicates.");
  }
  if (!exactSchedule(expression)) {
    return invalid(
      "expression",
      "Enter a valid five-field schedule of at most 512 bytes."
    );
  }
  return original === expression
    ? source
    : editJsonSource(source, ["expression"], JSON.stringify(expression));
};

const sequenceSource = (
  draft: SequenceDraft,
  facts: FlowFacts,
  source: string
): string | Invalid => {
  if (draft.stages.length < 2 || draft.stages.length > 8) {
    return invalid("stages", "Use 2 to 8 stages.");
  }
  const stages: string[] = [];
  for (const [index, stage] of draft.stages.entries()) {
    const issue = (error: Invalid) =>
      invalid(
        `stages[${index}].${error.field}`,
        `Stage ${index + 1}: ${error.message}`
      );
    const entity = resolveSource(stage, facts);
    if ("ok" in entity) {
      return issue(entity);
    }
    const tests = [stage.test, ...stage.additionalTests];
    if (tests.length > 8) {
      return issue(invalid("comparisons", "Use at most 8 comparisons."));
    }
    const comparisons: string[] = [];
    for (const [i, test] of tests.entries()) {
      const error = predicateError(entity, test);
      if (error) {
        return issue({
          ...error,
          field: `comparisons[${i}].${error.field}`,
        });
      }
      comparisons.push(patchPredicate(undefined, test));
    }
    const seconds = durationSeconds(stage.amount, stage.unit);
    if (seconds === undefined) {
      return issue(
        invalid("amount", "Enter a whole duration from 1 second to 30 days.")
      );
    }
    const base = JSON.stringify({
      kind: "held_state",
      entity_id: entity.id,
      for_seconds: seconds,
    });
    stages.push(
      editJsonSource(base, ["comparisons"], `[${comparisons.join(",")}]`)
    );
  }
  const next = editJsonSource(source, ["stages"], `[${stages.join(",")}]`);
  if (!draft.within) {
    return "within_seconds" in JSON.parse(source)
      ? editJsonSource(next, ["within_seconds"], undefined)
      : next;
  }
  const seconds = durationSeconds(draft.within.amount, draft.within.unit);
  return seconds === undefined
    ? invalid("within", "Enter a whole window from 1 second to 30 days.")
    : editJsonSource(next, ["within_seconds"], String(seconds));
};

const fragment = (
  draft: TriggerDraft,
  facts: FlowFacts,
  id: string,
  original: string,
  existing?: AutomationTrigger
): string | Invalid => {
  if (draft.kind === "advanced") {
    return existing
      ? draft.source
      : invalid("kind", "Choose a Trigger to add.");
  }
  const prior = existing?.kind === draft.kind ? existing : undefined;
  const source = prior ? original : JSON.stringify({ id, kind: draft.kind });
  if (draft.kind === "cron") {
    return scheduleSource(
      draft,
      source,
      prior?.kind === "cron" ? prior.expression : undefined
    );
  }
  if (draft.kind === "sequence") {
    return sequenceSource(draft, facts, source);
  }
  return deviceSource(draft, facts, source, prior);
};

const groups = (trigger: ReadingTrigger) =>
  [
    ["comparisons", trigger.comparisons ?? []],
    [
      "previous_comparisons",
      trigger.kind === "observation"
        ? (trigger.previous_comparisons ?? [])
        : [],
    ],
  ] as const;

const advancedComparisonError = (
  trigger: ReadingTrigger,
  source: string,
  prior: ReadingTrigger,
  original: string,
  entity: Entity
): Invalid | undefined => {
  for (const [group, values] of groups(trigger)) {
    const retained =
      groups(prior)
        .find(([key]) => key === group)?.[1]
        .map((_, index) => jsonSourceAt(original, [group, index])) ?? [];
    for (const [index, value] of values.entries()) {
      const found = retained.indexOf(jsonSourceAt(source, [group, index]));
      if (found !== -1) {
        retained.splice(found, 1);
      } else if (
        !supportedPredicate(entity, predicateAt(source, group, index, value))
      ) {
        return invalid(
          group,
          "Keep the exact comparison or edit it in Settings."
        );
      }
    }
  }
};

// Advanced controls may keep opaque comparisons verbatim while editing a
// sibling. Never allow a new unsupported value through this path.
const advancedError = (
  trigger: AutomationTrigger,
  source: string,
  prior: AutomationTrigger,
  original: string,
  facts: FlowFacts
): Invalid | undefined => {
  if (prior.kind !== trigger.kind) {
    return invalid("kind", "Choose a replacement Trigger.");
  }
  if (trigger.kind === "cron") {
    return exactSchedule(trigger.expression)
      ? undefined
      : invalid(
          "expression",
          "Enter a valid five-field schedule of at most 512 bytes."
        );
  }
  if (trigger.kind === "sequence" || prior.kind === "sequence") {
    return source === original
      ? undefined
      : invalid("stages", "Edit this sequence in Settings.");
  }
  if (prior.kind === "cron" || prior.entity_id !== trigger.entity_id) {
    return invalid("entityId", "Choose a replacement Entity in the builder.");
  }
  const entity = facts.entities.find((item) => item.id === trigger.entity_id);
  if (
    !entity ||
    !facts.devices.some((device) => device.id === entity.device_id)
  ) {
    return invalid(
      "entityId",
      "This Entity is unavailable. Choose a replacement."
    );
  }
  if (trigger.kind === "entity_event") {
    return eventError(entity, trigger.event_name);
  }
  if (prior.kind === "entity_event" || !hasReadings(entity)) {
    return invalid("entityId", "Choose an Entity with readings.");
  }
  if (
    trigger.kind === "held_state" &&
    !digits.test(jsonSourceAt(source, ["for_seconds"]))
  ) {
    return invalid(
      "amount",
      "Enter a whole duration from 1 second to 30 days."
    );
  }
  return advancedComparisonError(trigger, source, prior, original, entity);
};

export const prepareTrigger = (
  draft: TriggerDraft | undefined,
  facts: FlowFacts,
  document: AutomationDocument,
  triggerId?: string
): Candidate => {
  if (!draft) {
    return invalid("kind", "Choose a Trigger.");
  }
  const { triggers } = document.definition;
  const adding = triggerId === undefined;
  const index = adding
    ? triggers.length
    : triggers.findIndex((item) => item.id === triggerId);
  if (index < 0) {
    return invalid("id", "This Trigger no longer exists. Reopen the editor.");
  }
  if (adding && index >= 32) {
    return invalid("document", "An Automation can have at most 32 Triggers.");
  }
  const id = triggerId ?? newDocumentID(document, "trigger");
  const path = ["triggers", index];
  try {
    const prior = triggers[index];
    const original = adding ? "" : documentValue(document, path);
    const source = fragment(draft, facts, id, original, prior);
    if (typeof source !== "string") {
      return source;
    }
    const candidate = adding
      ? sequenceDocument(document, ["triggers"], (items) => [...items, source])
      : editAutomationDocument(document, path, source);
    const trigger = candidate.definition.triggers[index];
    if (
      trigger.id !== id ||
      candidate.definition.triggers.length !== triggers.length + Number(adding)
    ) {
      return invalid(
        "id",
        "Keep the original Trigger ID and edit one Trigger at a time."
      );
    }
    if (draft.kind === "advanced") {
      const issue = advancedError(trigger, source, prior, original, facts);
      if (issue) {
        return issue;
      }
    }
    return { ok: true, trigger, source: documentValue(candidate, path) };
  } catch (error) {
    return invalid(
      "document",
      error instanceof Error ? error.message : "Check the Trigger fields."
    );
  }
};

const requiresDeviceReplacement = (
  original: DeviceDraft,
  next: DeviceDraft,
  facts: FlowFacts
): boolean => {
  if (
    original.kind === "observation" &&
    next.kind === "observation" &&
    original.match !== next.match
  ) {
    return true;
  }
  if (original.entityId === next.entityId) {
    return false;
  }
  const target = selectedEntity(facts, next);
  if (!target) {
    return true;
  }
  if (original.kind === "entity_event") {
    return !eventNames(target)?.includes(original.eventName ?? "");
  }
  const retained = retargetTrigger(original, facts, target);
  return (
    retained.kind === "entity_event" ||
    original.test !== retained.test ||
    (original.kind === "observation" &&
      retained.kind === "observation" &&
      original.match !== retained.match)
  );
};

export const requiresReplacement = (
  original: TriggerDraft,
  next: TriggerDraft,
  facts: FlowFacts
): boolean => {
  if (original.kind !== next.kind || original.kind === "advanced") {
    return true;
  }
  if (original.kind === "sequence" || next.kind === "sequence") {
    return false;
  }
  if (original.kind === "cron") {
    return (
      original.repeat === "advanced" &&
      next.kind === "cron" &&
      next.repeat !== "advanced"
    );
  }
  if (next.kind === "advanced" || next.kind === "cron") {
    return true;
  }
  return requiresDeviceReplacement(original, next, facts);
};
