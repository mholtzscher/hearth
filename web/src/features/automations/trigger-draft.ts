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
  eventNames,
  hasReadings,
  sameNumber,
  triggerReadings,
} from "./reading-values";
import { openSequence, sequenceSource } from "./sequence-draft";
import type { SequenceDraft, SequenceStageDraft } from "./sequence-draft";
import {
  availableEntity,
  exactOperand,
  invalid,
  patchPredicate,
  predicateAt,
  predicateError,
  readingAt,
  resolveSource,
  selectedEntity,
  supportedPredicate,
  triggerEntities,
} from "./trigger-draft-fields";
import type {
  Group,
  Invalid,
  PredicateDraft,
  Selection,
} from "./trigger-draft-fields";
import {
  clock,
  exactSchedule,
  scheduleExpression,
  scheduleParts,
} from "./trigger-schedule-values";
import type { ScheduleDraft } from "./trigger-schedule-values";

export {
  patchPredicate,
  supportedPredicate,
  triggerEntities,
} from "./trigger-draft-fields";
export type { PredicateDraft, Selection } from "./trigger-draft-fields";
export {
  days,
  exactSchedule,
  scheduleExpression,
  scheduleParts,
  scheduleTime,
} from "./trigger-schedule-values";
export type { Day, ScheduleDraft } from "./trigger-schedule-values";

export type TriggerDraft =
  | ScheduleDraft
  | SequenceDraft
  | { kind: "advanced"; source: string }
  | DeviceTriggerDraft;
export type DeviceDraft = DeviceTriggerDraft | SequenceStageDraft;
type DeviceTriggerDraft =
  | (Selection & { kind: "entity_event"; eventName?: string })
  | (Selection & {
      kind: "observation";
      match?: "first-or-changed" | "report" | "rise" | "fall" | "on" | "off";
      test?: PredicateDraft;
    });
export type Candidate =
  | Invalid
  | { ok: true; source: string; trigger: AutomationTrigger };

export const isSwitch = (entity: Entity) => entity.type === "hearth.power/v1";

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
  const previous = selectedEntity(facts, draft);
  const canRetainPredicate = (reading: PredicateDraft, operand = reading) => {
    const before = readingAt(previous, reading);
    const after = readingAt(entity, reading);
    return (
      before &&
      after &&
      before.field.value_type === after.field.value_type &&
      before.quantity?.unit === after.quantity?.unit &&
      exactOperand(after, operand)
    );
  };
  if (next.kind === "stage") {
    next.additionalTests = next.additionalTests.filter((item) =>
      canRetainPredicate(item)
    );
  }
  return canRetainPredicate(test, predicate) ? next : { ...next, test: {} };
};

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
  const entity = availableEntity(facts, trigger.entity_id);
  if (!entity) {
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
  return openObservation(trigger, source, entity, test) ?? advanced;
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

const deviceSource = (
  draft: DeviceTriggerDraft,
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
  const tests = observationTests(draft, entity);
  return "ok" in tests
    ? tests
    : observationSource(
        next,
        prior?.kind === "observation" ? prior : undefined,
        tests,
        draft.match === "report"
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

const groups = (trigger: AutomationObservationTrigger) =>
  [
    ["comparisons", trigger.comparisons ?? []],
    ["previous_comparisons", trigger.previous_comparisons ?? []],
  ] as const;

const advancedComparisonError = (
  trigger: AutomationObservationTrigger,
  source: string,
  prior: AutomationObservationTrigger,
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
  const entity = availableEntity(facts, trigger.entity_id);
  if (!entity) {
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
  original: DeviceTriggerDraft,
  next: DeviceTriggerDraft,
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
