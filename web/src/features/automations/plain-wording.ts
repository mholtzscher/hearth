import { automationJsonFieldSource } from "../../api/automation-json";
import type { JsonPath } from "../../api/automation-json";
import type {
  AutomationBranchCondition,
  AutomationCommandStep,
  AutomationComparison,
  AutomationObservationTrigger,
  AutomationSequenceStage,
  AutomationStep,
  AutomationTrigger,
  Entity,
} from "../../api/types";
import { stateField, resolveQuantity } from "../views/bindings/state-fields";
import { stateWords } from "../views/bindings/words";
import { playbackWords } from "../views/cards/media-player/words";
import { activityWords, modeWords } from "../views/cards/thermostat/words";
import { dateTimeSummary } from "./date-time-wording";
import { automationDurationText } from "./definition-tree";
import { getOperationParametersSchema } from "./operation-parameters";
import { readingsFor } from "./reading-values";

/**
 * Household wording for an Automation definition. A rule produces a phrase
 * only when it positively recognises the construct; otherwise it returns
 * nothing (or an exact part), and the caller shows the read view's exact
 * wording for that part. Nothing here guesses at meaning Hearth does not know:
 * a binary sensor turns on, not "opens", because its type says only on or off.
 */

/** One piece of a phrase: text, or a reference its renderer names. */
export type PlainPart =
  | string
  | { keyword: "and" | "or" | "started by" | "previously" }
  | { entity: string }
  | { automation: string }
  /** A link to one retained Run or Skip of an Automation. */
  | { history: { automation: string; entry: string; text: string } }
  /** Household-supplied text, such as a notification message, shown in quotes. */
  | { quote: string }
  /** An expression or exact comparison token, shown verbatim. */
  | { expression: string }
  | { exactCondition: AutomationBranchCondition; path: JsonPath }
  | { exactTrigger: AutomationTrigger; path: JsonPath };
export type Phrase = readonly PlainPart[];

/** What the wording may know beyond the definition: Entities in household units, destination names. */
export interface PlainFacts {
  entity: (id: string) => Entity | undefined;
  destinationName: (id: string) => string | undefined;
}

/** Keeps a number and its unit on one line, as "40 %". */
const nbsp = "\u00A0";
const lowerFirst = (text: string) =>
  /^[A-Z][a-z]/u.test(text) ? text[0].toLowerCase() + text.slice(1) : text;
const list = (items: string[], conjunction: "and" | "or") =>
  items.length < 2
    ? items.join("")
    : `${items.slice(0, -1).join(", ")} ${conjunction} ${items.at(-1)}`;

// Schedules

const weekdayName = (day: number) =>
  // 4 January 2026 is a Sunday; Core numbers weekdays from Sunday = 0.
  new Date(Date.UTC(2026, 0, 4 + day)).toLocaleDateString(undefined, {
    weekday: "long",
    timeZone: "UTC",
  });
const dayNames = ["SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"];
/** A household clock time; the wall clock is the household's, so no zone shifts it. */
const clockTime = (hour: number, minute: number) =>
  new Date(Date.UTC(2026, 0, 1, hour, minute)).toLocaleTimeString(undefined, {
    hour: "numeric",
    minute: "2-digit",
    timeZone: "UTC",
  });

const integer = (text: string, minimum: number, maximum: number) => {
  if (!/^\d+$/u.test(text)) {
    return;
  }
  const value = Number(text);
  return value >= minimum && value <= maximum ? value : undefined;
};
const weekday = (text: string) => {
  const named = dayNames.indexOf(text.toUpperCase());
  return named === -1 ? integer(text, 0, 6) : named;
};
/** Values, lists and ascending ranges; steps are left to the exact expression. */
const valueSet = (
  field: string,
  parse: (text: string) => number | undefined,
  all: number[]
): number[] | undefined => {
  if (field === "*") {
    return all;
  }
  const values = new Set<number>();
  for (const part of field.split(",")) {
    const [from, to, ...rest] = part.split("-");
    const start = parse(from);
    const end = to === undefined ? start : parse(to);
    if (
      rest.length > 0 ||
      start === undefined ||
      end === undefined ||
      end < start
    ) {
      return undefined;
    }
    for (let value = start; value <= end; value += 1) {
      values.add(value);
    }
  }
  return [...values].toSorted((a, b) => a - b);
};
const sameDays = (days: number[], expected: number[]) =>
  days.length === expected.length &&
  days.every((day, index) => day === expected[index]);

/** The days a schedule runs on: "" for every day, else words such as "on weekends". */
const dayWords = (days: number[]): string => {
  if (days.length === 7) {
    return "";
  }
  if (sameDays(days, [1, 2, 3, 4, 5])) {
    return "on weekdays";
  }
  if (sameDays(days, [0, 6])) {
    return "on weekends";
  }
  return `on ${list(
    days.map((day) => `${weekdayName(day)}s`),
    "and"
  )}`;
};

/** A repeat within each hour, or undefined for a shape left exact. */
const intervalWords = (
  minuteField: string,
  hourField: string
): string | undefined => {
  if (hourField !== "*") {
    return undefined;
  }
  if (minuteField === "*") {
    return "every minute";
  }
  const minute = integer(minuteField, 0, 59);
  if (minute !== undefined) {
    return minute === 0
      ? "every hour on the hour"
      : `every hour at ${minute} ${minute === 1 ? "minute" : "minutes"} past`;
  }
  const step = minuteField.startsWith("*/")
    ? integer(minuteField.slice(2), 1, 59)
    : undefined;
  // Only a step that divides the hour repeats evenly across the hour.
  if (step === undefined || 60 % step !== 0) {
    return undefined;
  }
  return step === 1 ? "every minute" : `every ${step} minutes`;
};

/** A cron expression in words, for the shapes a household sets; otherwise undefined. */
export const plainSchedule = (expression: string): string | undefined => {
  const fields = expression.trim().split(/\s+/u);
  const [minuteField, hourField, dayOfMonth, month, weekdayField] = fields;
  if (fields.length !== 5 || dayOfMonth !== "*" || month !== "*") {
    return undefined;
  }
  const days = valueSet(weekdayField, weekday, [0, 1, 2, 3, 4, 5, 6]);
  if (!days) {
    return undefined;
  }
  const onDays = dayWords(days);
  const minute = integer(minuteField, 0, 59);
  const hours = valueSet(hourField, (text) => integer(text, 0, 23), []);
  if (minute !== undefined && hours && hours.length > 0) {
    const times = list(
      hours.map((hour) => clockTime(hour, minute)),
      "and"
    );
    if (!onDays) {
      return `every day at ${times}`;
    }
    return onDays === "on weekdays"
      ? `every weekday at ${times}`
      : `${onDays} at ${times}`;
  }
  const interval = intervalWords(minuteField, hourField);
  if (!interval) {
    return undefined;
  }
  return onDays ? `${interval} ${onDays}` : interval;
};

// State

interface Predicate {
  /** Words naming a nested field, such as "mode", before the verb. */
  field?: string;
  negated: boolean;
  /** The State in words, such as "on", "locked" or "above 10 lx". */
  words: string;
}

const sourceOf = (entity: Entity, pointer: string) => ({
  entity_id: entity.id,
  entity_type: entity.type,
  field: pointer,
});
/** A nested field's name in words, from its catalogued pointer. */
const fieldWords = (pointer: string) =>
  pointer.slice(1).replaceAll("_", " ").replaceAll("/", " ");

/** A boolean or text State value in the words its cards use, lowercased for a sentence. */
const valueWords = (
  entity: Entity,
  pointer: string,
  value: unknown
): string | undefined => {
  const field = stateField(sourceOf(entity, pointer));
  if (!field) {
    return undefined;
  }
  if (field.value_type === "boolean") {
    return typeof value === "boolean"
      ? lowerFirst(stateWords(value, sourceOf(entity, pointer)) ?? "")
      : undefined;
  }
  if (field.value_type !== "string" || typeof value !== "string") {
    return undefined;
  }
  if (field.enum && !field.enum.includes(value)) {
    return undefined;
  }
  const tables: Record<string, Record<string, string>> = {
    "hearth.thermostat/v1/mode": modeWords,
    "hearth.thermostat/v1/activity": activityWords,
    "hearth.mediaplayer/v1/playback": playbackWords,
  };
  const table = tables[entity.type + pointer];
  const words = table
    ? table[value]
    : stateWords(value, sourceOf(entity, pointer));
  return words === undefined ? undefined : lowerFirst(words);
};

/**
 * A canonical operand in the Entity's household unit. Definitions hold
 * canonical numbers; the shown unit is used only when it is the canonical unit
 * or an exact metric rescaling of it (milli-Celsius to Celsius).
 */
const quantityWords = (
  entity: Entity,
  pointer: string,
  operand: unknown
): string | undefined => {
  const field = stateField(sourceOf(entity, pointer));
  if (
    !field ||
    (field.value_type !== "number" && field.value_type !== "integer") ||
    typeof operand !== "number"
  ) {
    return undefined;
  }
  let canonical: string;
  try {
    canonical = resolveQuantity(field, entity.support).unit;
  } catch {
    return undefined;
  }
  const shown = entity.quantities?.[pointer];
  if (!shown) {
    return undefined;
  }
  let value: number;
  if (shown.unit === canonical) {
    value = operand;
  } else if (canonical === "mCel" && shown.unit === "Cel") {
    value = operand / 1000;
  } else {
    return undefined;
  }
  return shown.label ? `${value}${nbsp}${shown.label}` : String(value);
};

const numericWords: Partial<
  Record<AutomationComparison["operator"], (value: string) => string>
> = {
  lt: (value) => `below ${value}`,
  lte: (value) => `at most ${value}`,
  gt: (value) => `above ${value}`,
  gte: (value) => `at least ${value}`,
  eq: (value) => value,
};

const open = (words: string): Predicate => ({ negated: false, words });

/** Cover position in the cover card's words: Closed at 0 %, Open above it. */
const coverPredicate = ({
  operator,
  operand,
}: AutomationComparison): Predicate | undefined => {
  if (typeof operand !== "number" || !Number.isInteger(operand)) {
    return undefined;
  }
  switch (operator) {
    case "gt": {
      return open(operand === 0 ? "open" : `more than ${operand}${nbsp}% open`);
    }
    case "gte": {
      return open(
        operand >= 100 ? "fully open" : `at least ${operand}${nbsp}% open`
      );
    }
    case "lt": {
      return open(`less than ${operand}${nbsp}% open`);
    }
    case "lte": {
      return open(operand <= 0 ? "closed" : `at most ${operand}${nbsp}% open`);
    }
    case "eq": {
      if (operand <= 0) {
        return open("closed");
      }
      return open(operand >= 100 ? "fully open" : `${operand}${nbsp}% open`);
    }
    case "ne": {
      return operand <= 0 ? { negated: true, words: "closed" } : undefined;
    }
    default: {
      return undefined;
    }
  }
};

/** Keep non-round-tripping tokens exact, including both sides of a crossing. */
const needsExactOperand = (comparison: AutomationComparison) => {
  const { operand } = comparison;
  if (typeof operand !== "number") {
    return operand !== null && typeof operand === "object";
  }
  const token = automationJsonFieldSource(comparison, "operand");
  return (
    Math.abs(operand) > Number.MAX_SAFE_INTEGER ||
    (token !== undefined && token !== String(operand))
  );
};

/** One comparison against an Entity's State in words, or undefined if not recognised. */
const comparisonPredicate = (
  entity: Entity,
  comparison: AutomationComparison
): Predicate | undefined => {
  if (needsExactOperand(comparison)) {
    return undefined;
  }
  const { value_pointer: pointer, operator, operand } = comparison;
  if (entity.type === "hearth.cover/v1" && pointer === "/position") {
    return coverPredicate(comparison);
  }
  const field = pointer ? fieldWords(pointer) : undefined;
  const text = valueWords(entity, pointer, operand);
  if (text !== undefined) {
    if (operator !== "eq" && operator !== "ne") {
      return undefined;
    }
    return { field, negated: operator === "ne", words: text };
  }
  const quantity = quantityWords(entity, pointer, operand);
  if (quantity === undefined) {
    return undefined;
  }
  if (operator === "ne") {
    return { field, negated: true, words: quantity };
  }
  const words = numericWords[operator];
  return words ? { field, negated: false, words: words(quantity) } : undefined;
};

/** A named subject and its predicate, or a standalone phrase such as a group. */
export type Description =
  | { entity: string; detail: Phrase }
  | { phrase: Phrase; code?: boolean };

export const sentence = (description: Description): Phrase =>
  "entity" in description
    ? [{ entity: description.entity }, " ", ...description.detail]
    : description.phrase;

const fieldPrefix = (predicate: Predicate) =>
  predicate.field ? `${predicate.field} ` : "";

/**
 * A recorded State value in words, as "Garage door was 40 % open". The value
 * is canonical, like an operand; anything not recognised returns undefined.
 */
export const readingPhrase = (
  facts: PlainFacts,
  entityId: string,
  pointer: string,
  value: unknown
): Phrase | undefined => {
  const entity = facts.entity(entityId);
  if (!entity) {
    return undefined;
  }
  if (entity.type === "hearth.cover/v1" && pointer === "/position") {
    const predicate = coverPredicate({
      value_pointer: pointer,
      operator: "eq",
      operand: value,
    });
    return predicate && [{ entity: entityId }, ` was ${predicate.words}`];
  }
  const words =
    valueWords(entity, pointer, value) ?? quantityWords(entity, pointer, value);
  if (words === undefined) {
    return undefined;
  }
  return pointer
    ? [{ entity: entityId }, ` ${fieldWords(pointer)} was ${words}`]
    : [{ entity: entityId }, ` was ${words}`];
};

// The inspector has the source tokens. A parsed integer may already be rounded.
export const exactValue = "See exact value in inspector";
export const unsafeNumber = (value: unknown) =>
  typeof value === "number" && Math.abs(value) > Number.MAX_SAFE_INTEGER;

const operators = { eq: "=", ne: "≠", lt: "<", lte: "≤", gt: ">", gte: "≥" };

const joinPhrases = (phrases: Phrase[], separator: Phrase): PlainPart[] =>
  phrases.flatMap((phrase, index) =>
    index === 0 ? [...phrase] : [...separator, ...phrase]
  );

const unavailableReading = "Unavailable reading";

export const readingLabel = (entity: Entity | undefined, pointer: string) =>
  readingsFor(entity).find((reading) => reading.path === pointer)?.label ??
  unavailableReading;

const criteria = (
  entity: Entity | undefined,
  comparisons: AutomationComparison[] = [],
  canonical = false
): Phrase =>
  joinPhrases(
    comparisons.map((comparison): Phrase => {
      const { value_pointer: pointer, operator, operand } = comparison;
      const label = pointer ? readingLabel(entity, pointer) : undefined;
      if (operand !== null && typeof operand === "object") {
        return [
          label && label !== unavailableReading
            ? `${label} · saved comparison`
            : (label ?? "Saved comparison"),
        ];
      }
      const field = label ? lowerFirst(label) : "value";
      const quantity =
        entity && !canonical && !needsExactOperand(comparison)
          ? quantityWords(entity, pointer, operand)
          : undefined;
      const value = quantity ?? {
        expression:
          automationJsonFieldSource(comparison, "operand") ??
          (unsafeNumber(operand) ? exactValue : JSON.stringify(operand)),
      };
      return [field, ` ${operators[operator]} `, value];
    }),
    [" ", { keyword: "and" }, " "]
  );

const exactObservation = (
  entity: Entity | undefined,
  trigger: AutomationObservationTrigger
) => {
  const changed = trigger.dispositions.includes("applied");
  const unchanged = trigger.dispositions.includes("unchanged");
  let report = "reports an unchanged reading";
  if (changed) {
    report = unchanged ? "reports a reading" : "changes";
  }
  // Compare both readings in canonical units if either must stay exact.
  const exact =
    trigger.comparisons?.some(needsExactOperand) ||
    trigger.previous_comparisons?.some(needsExactOperand);
  const now = criteria(entity, trigger.comparisons, exact);
  const before = criteria(entity, trigger.previous_comparisons, exact);
  const detail: PlainPart[] = [report];
  if (now.length) {
    detail.push(" · ", ...now);
  }
  if (before.length) {
    detail.push(" · ", { keyword: "previously" }, " ", ...before);
  }
  return detail;
};

// Triggers

const isBooleanField = (entity: Entity, pointer: string) =>
  stateField(sourceOf(entity, pointer))?.value_type === "boolean";

/** A change pinned by a previous comparison on the same field, such as "rises above 10 lx". */
const transitionDetail = (
  entity: Entity,
  predicate: Predicate,
  comparison: AutomationComparison,
  before: AutomationComparison
): string | undefined => {
  const pointer = comparison.value_pointer;
  if (before.value_pointer !== pointer || needsExactOperand(before)) {
    return undefined;
  }
  const field = fieldPrefix(predicate);
  if (valueWords(entity, pointer, comparison.operand) !== undefined) {
    const boolean = isBooleanField(entity, pointer);
    const leaves =
      (before.operator === "ne" && before.operand === comparison.operand) ||
      (boolean &&
        before.operator === "eq" &&
        before.operand === !comparison.operand);
    const verb = boolean ? "turns" : "becomes";
    return comparison.operator === "eq" && leaves
      ? `${field}${verb} ${predicate.words}`
      : undefined;
  }
  const quantity = quantityWords(entity, pointer, comparison.operand);
  if (!quantity || before.operand !== comparison.operand) {
    return undefined;
  }
  if (before.operator === "lte" && comparison.operator === "gt") {
    return `${field}rises above ${quantity}`;
  }
  if (before.operator === "gte" && comparison.operator === "lt") {
    return `${field}drops below ${quantity}`;
  }
  return undefined;
};

/** A matching report of the whole State, without a previous comparison. */
const reportDetail = (
  entity: Entity,
  predicate: Predicate,
  comparison: AutomationComparison,
  unchanged: boolean
): string | undefined => {
  const pointer = comparison.value_pointer;
  if (pointer !== "") {
    // An applied report can change another field while this one stays put.
    return undefined;
  }
  if (unchanged) {
    return `reports ${predicate.words}`;
  }
  if (
    comparison.operator === "eq" &&
    valueWords(entity, pointer, comparison.operand) !== undefined
  ) {
    const verb = isBooleanField(entity, pointer) ? "turns" : "becomes";
    return `${verb} ${predicate.words}`;
  }
  return `changes and is ${predicate.words}`;
};

/**
 * An Observation Trigger. An `applied` report changed the State, so a
 * comparison on the whole State reads as a change to it; `unchanged` reports
 * read as reports; a field inside a composite State needs a previous
 * comparison to pin the change.
 */
const observationDetail = (
  entity: Entity,
  trigger: AutomationObservationTrigger
): string | undefined => {
  const dispositions = new Set(trigger.dispositions);
  const unchanged = dispositions.has("unchanged");
  if (!dispositions.has("applied")) {
    return undefined;
  }
  const current = trigger.comparisons ?? [];
  const previous = trigger.previous_comparisons ?? [];
  if (current.length === 0 && previous.length === 0) {
    return unchanged ? "reports a reading" : "changes";
  }
  if (current.length !== 1 || previous.length > 1) {
    return undefined;
  }
  const [comparison] = current;
  const predicate = comparisonPredicate(entity, comparison);
  if (!predicate || predicate.negated) {
    return undefined;
  }
  if (previous.length === 0) {
    return reportDetail(entity, predicate, comparison, unchanged);
  }
  return unchanged
    ? undefined
    : transitionDetail(entity, predicate, comparison, previous[0]);
};

const heldDetail = (
  entity: Entity,
  comparisons: AutomationComparison[]
): string | undefined => {
  const predicates: Predicate[] = [];
  for (const comparison of comparisons) {
    const predicate = comparisonPredicate(entity, comparison);
    if (
      !predicate ||
      predicate.negated ||
      (predicates.length && predicate.field !== predicates[0].field)
    ) {
      return undefined;
    }
    predicates.push(predicate);
  }
  if (!predicates.length) {
    return undefined;
  }
  return `${fieldPrefix(predicates[0])}has been ${list(
    predicates.map((predicate) => predicate.words),
    "and"
  )}`;
};

/** Keep exact references for rich read views; inline the criteria on the flow. */
type Fallback = "reference" | "inline" | "names";

const describeStage = (
  facts: PlainFacts,
  stage: AutomationSequenceStage,
  fallback: Fallback
): Description | undefined => {
  const entity = facts.entity(stage.entity_id);
  const held = entity && heldDetail(entity, stage.comparisons);
  if (!held && fallback === "reference") {
    return undefined;
  }
  const detail = held ? [held] : criteria(entity, stage.comparisons);
  return {
    entity: stage.entity_id,
    detail: [
      ...detail,
      ` for ${automationDurationText(stage.for_seconds * 1000)}`,
    ],
  };
};

export const describeTrigger = (
  facts: PlainFacts,
  trigger: AutomationTrigger,
  fallback: Fallback
): Description | undefined => {
  switch (trigger.kind) {
    case "cron": {
      const schedule = plainSchedule(trigger.expression);
      if (schedule !== undefined) {
        return { phrase: [schedule] };
      }
      return fallback === "reference"
        ? undefined
        : expressionDescription(trigger.expression);
    }
    case "entity_event": {
      return {
        entity: trigger.entity_id,
        detail: [
          "sends ",
          { quote: trigger.event_name.replaceAll(/[_-]+/gu, " ") },
        ],
      };
    }
    case "sequence": {
      if (trigger.stages.length === 1) {
        return describeStage(facts, trigger.stages[0], fallback);
      }
      const stages: Phrase[] = [];
      for (const stage of trigger.stages) {
        const description = describeStage(facts, stage, fallback);
        if (!description) {
          return undefined;
        }
        stages.push(sentence(description));
      }
      const phrase = joinPhrases(stages, [", then "]);
      if (trigger.within_seconds !== undefined) {
        const window = automationDurationText(trigger.within_seconds * 1000);
        phrase.push(` (finish within ${window} after stage 1 is confirmed)`);
      }
      return { phrase };
    }
    case "observation": {
      const entity = facts.entity(trigger.entity_id);
      const detail = entity && observationDetail(entity, trigger);
      if (!detail && fallback === "reference") {
        return undefined;
      }
      return {
        entity: trigger.entity_id,
        detail: detail ? [detail] : exactObservation(entity, trigger),
      };
    }
    default: {
      return undefined;
    }
  }
};

export const plainTrigger = (
  facts: PlainFacts,
  trigger: AutomationTrigger
): Phrase | undefined => {
  const description = describeTrigger(facts, trigger, "reference");
  return description && sentence(description);
};

// Conditions

const composite = (condition: AutomationBranchCondition) =>
  condition.kind === "all" ||
  condition.kind === "any" ||
  condition.kind === "not" ||
  (condition.kind === "trigger" && condition.trigger_ids.length > 1);

const stateDescription = (
  entity: string,
  predicate: Predicate,
  age = ""
): Description => ({
  entity,
  detail: [
    `${fieldPrefix(predicate)}is ${predicate.negated ? "not " : ""}${predicate.words}${age}`,
  ],
});

const negatedStateDescription = (
  facts: PlainFacts,
  inner: AutomationBranchCondition
): Description | undefined => {
  if (inner.kind !== "entity_state" || inner.max_age_seconds !== undefined) {
    return undefined;
  }
  const entity = facts.entity(inner.entity_id);
  const predicate = entity && comparisonPredicate(entity, inner);
  if (!predicate) {
    return undefined;
  }
  return stateDescription(inner.entity_id, {
    ...predicate,
    negated: !predicate.negated,
  });
};

const expressionDescription = (expression: string): Description => ({
  phrase: [{ expression }],
  code: true,
});

const groupPhrase = (kind: "all" | "any", children: Phrase[]): Phrase => {
  if (children.length === 1) {
    return children[0];
  }
  if (children.length === 2) {
    return joinPhrases(children, [
      " ",
      { keyword: kind === "all" ? "and" : "or" },
      " ",
    ]);
  }
  return [
    kind === "all" ? "all of these: " : "any of these: ",
    ...joinPhrases(children, ["; "]),
  ];
};

const startedBy = (phrases: Phrase[]): Description => ({
  phrase: [
    { keyword: "started by" },
    " ",
    ...joinPhrases(phrases, [" ", { keyword: "or" }, " "]),
  ],
});

const missingTrigger = (ids: string[], fallback: Fallback) =>
  startedBy(
    fallback === "names" ? [["an unavailable trigger"]] : ids.map((id) => [id])
  );

export const describeCondition = (
  facts: PlainFacts,
  condition: AutomationBranchCondition,
  path: JsonPath,
  triggers: readonly AutomationTrigger[],
  fallback: Fallback,
  inlineTrigger?: (trigger: AutomationTrigger) => Phrase
): Description => {
  const exact: Description = { phrase: [{ exactCondition: condition, path }] };
  const child = (value: AutomationBranchCondition, at: JsonPath): Phrase => {
    const phrase = sentence(
      describeCondition(facts, value, at, triggers, fallback, inlineTrigger)
    );
    return composite(value) ? ["(", ...phrase, ")"] : phrase;
  };
  switch (condition.kind) {
    case "entity_state": {
      const entity = facts.entity(condition.entity_id);
      const predicate = entity && comparisonPredicate(entity, condition);
      const age =
        condition.max_age_seconds === undefined
          ? ""
          : ` (reading at most ${automationDurationText(condition.max_age_seconds * 1000)} old)`;
      if (predicate) {
        return stateDescription(condition.entity_id, predicate, age);
      }
      return fallback === "reference"
        ? exact
        : {
            entity: condition.entity_id,
            detail: [...criteria(entity, [condition]), age],
          };
    }
    case "date_time": {
      return { phrase: [dateTimeSummary(condition)] };
    }
    case "expression": {
      return expressionDescription(condition.expr);
    }
    case "trigger": {
      const indices = condition.trigger_ids.map((id) =>
        triggers.findIndex((trigger) => trigger.id === id)
      );
      if (indices.includes(-1)) {
        return fallback === "reference"
          ? exact
          : missingTrigger(condition.trigger_ids, fallback);
      }
      const phrases = indices.map((index): Phrase => {
        const trigger = triggers[index];
        if (fallback !== "reference" && inlineTrigger) {
          return inlineTrigger(trigger);
        }
        const description = describeTrigger(facts, trigger, fallback);
        return description
          ? sentence(description)
          : [{ exactTrigger: trigger, path: ["triggers", index] }];
      });
      return startedBy(phrases);
    }
    case "all":
    case "any": {
      const [onlyChild] = condition.children;
      if (condition.children.length === 1 && onlyChild.kind === "expression") {
        return expressionDescription(onlyChild.expr);
      }
      const children = condition.children.map((value, index) =>
        child(value, [...path, "children", index])
      );
      return { phrase: groupPhrase(condition.kind, children) };
    }
    case "not": {
      const inner = condition.child;
      if (inner.kind === "any") {
        const children = inner.children.map((value, index) =>
          child(value, [...path, "child", "children", index])
        );
        return {
          phrase: ["none of these: ", ...joinPhrases(children, ["; "])],
        };
      }
      const negated = negatedStateDescription(facts, inner);
      if (negated) {
        return negated;
      }
      return { phrase: ["not ", ...child(inner, [...path, "child"])] };
    }
    default: {
      return exact;
    }
  }
};

export const plainCondition = (
  facts: PlainFacts,
  condition: AutomationBranchCondition,
  path: JsonPath,
  triggers: readonly AutomationTrigger[]
): Phrase =>
  sentence(describeCondition(facts, condition, path, triggers, "reference"));

// Steps

export interface StepWording {
  phrase: Phrase;
  /** Secondary words shown under the phrase, such as a notification's title. */
  detail?: Phrase;
}

type Parameters = Record<string, unknown>;
interface CommandDescription {
  action: string;
  /** How to introduce the target when the sentence differs from the card. */
  beforeTarget?: string;
  value?: string;
}

type CommandRule = (
  parameters: Parameters,
  entity: Entity
) => CommandDescription | undefined;

const exactlyKeys = (parameters: Parameters, keys: string[]) =>
  Object.keys(parameters).toSorted().join(",") === keys.toSorted().join(",");
const only = (parameters: Parameters, key: string) =>
  exactlyKeys(parameters, [key]) ? parameters[key] : undefined;
const noParameters =
  (action: string, beforeTarget = action): CommandRule =>
  (parameters) =>
    exactlyKeys(parameters, []) ? { action, beforeTarget } : undefined;
const choice =
  (key: string, verbs: Record<string, string>): CommandRule =>
  (parameters) => {
    const value = only(parameters, key);
    return typeof value === "string" && Object.hasOwn(verbs, value)
      ? { action: verbs[value] }
      : undefined;
  };
const toggle =
  (key: string, on: string, off: string): CommandRule =>
  (parameters) => {
    const value = only(parameters, key);
    return typeof value === "boolean"
      ? { action: value ? on : off }
      : undefined;
  };
const percent =
  (key: string, action: string, beforeTarget: string): CommandRule =>
  (parameters) => {
    const value = only(parameters, key);
    return typeof value === "number"
      ? { action, beforeTarget, value: `${value}${nbsp}%` }
      : undefined;
  };
const text =
  (key: string, action: string, beforeTarget = action): CommandRule =>
  (parameters) => {
    const value = only(parameters, key);
    return typeof value === "string"
      ? { action, beforeTarget, value }
      : undefined;
  };

const coverPosition: CommandRule = (parameters) => {
  const position = only(parameters, "position");
  if (!Number.isInteger(position)) {
    return;
  }
  if (position === 0) {
    return { action: "Close" };
  }
  return position === 100
    ? { action: "Open" }
    : { action: "Set", value: `${String(position)}${nbsp}% open` };
};
const thermostatMode: CommandRule = (parameters) => {
  const mode = only(parameters, "mode");
  return typeof mode === "string" && Object.hasOwn(modeWords, mode)
    ? {
        action: "Set",
        value: lowerFirst(modeWords[mode as keyof typeof modeWords]),
      }
    : undefined;
};
const thermostatTarget: CommandRule = (parameters, entity) => {
  const target = quantityWords(
    entity,
    "/target_temperature",
    only(parameters, "temperature")
  );
  return target ? { action: "Set", value: target } : undefined;
};
const thermostatRange: CommandRule = (parameters, entity) => {
  if (!exactlyKeys(parameters, ["low", "high"])) {
    return;
  }
  const low = quantityWords(entity, "/target_temperature_low", parameters.low);
  const high = quantityWords(
    entity,
    "/target_temperature_high",
    parameters.high
  );
  return low && high
    ? { action: "Set", value: `heat at ${low} and cool at ${high}` }
    : undefined;
};

const commandRules: Record<string, CommandRule> = {
  "hearth.power/v1 set": toggle("value", "Turn on", "Turn off"),
  "hearth.lock/v1 set": choice("value", {
    locked: "Lock",
    unlocked: "Unlock",
  }),
  "hearth.brightness/v1 set": percent("value", "Set brightness", "Set"),
  "hearth.cover/v1 set": coverPosition,
  "hearth.cover/v1 stop": noParameters("Stop"),
  "hearth.enumsetting/v1 set": text("value", "Set"),
  "hearth.mediaplayer/v1 set_playback": choice("state", {
    playing: "Play",
    paused: "Pause",
    idle: "Stop",
  }),
  "hearth.mediaplayer/v1 set_volume": percent(
    "percent",
    "Set volume",
    "Set the volume of"
  ),
  "hearth.mediaplayer/v1 set_muted": toggle("muted", "Mute", "Unmute"),
  "hearth.mediaplayer/v1 next_track": noParameters(
    "Skip to the next track",
    "Skip to the next track on"
  ),
  "hearth.mediaplayer/v1 previous_track": noParameters(
    "Go back a track",
    "Go back a track on"
  ),
  "hearth.thermostat/v1 set_mode": thermostatMode,
  "hearth.thermostat/v1 set_target": thermostatTarget,
  "hearth.thermostat/v1 set_range": thermostatRange,
  "hearth.thermostat/v1 set_humidity": percent(
    "humidity",
    "Set humidity target",
    "Set the humidity target of"
  ),
  "hearth.thermostat/v1 set_fan_mode": text(
    "fan_mode",
    "Set fan",
    "Set the fan of"
  ),
};

export const commandDescription = (
  entity: Entity | undefined,
  { operation, parameters }: AutomationCommandStep
) => {
  const rule = entity && commandRules[`${entity.type} ${operation}`];
  return entity &&
    parameters &&
    rule &&
    getOperationParametersSchema(entity.type, operation)
    ? rule(parameters, entity)
    : undefined;
};

/** An unrecognised command has a card label but no household sentence. */
export const describeCommand = (
  facts: PlainFacts,
  step: AutomationCommandStep
): { detail: string; phrase?: Phrase } => {
  const entity = facts.entity(step.entity_id);
  const { operation, parameters, parameters_expr: expression } = step;
  if (parameters && Object.values(parameters).some(unsafeNumber)) {
    return { detail: `${operation} · ${exactValue}` };
  }
  const command = commandDescription(entity, step);
  if (!command) {
    const label = entity ? operation : `Unknown entity · ${operation}`;
    return {
      detail:
        expression === undefined
          ? label
          : `${label} · Parameters from ${expression}`,
    };
  }
  const { action, beforeTarget = action, value } = command;
  const phrase: PlainPart[] = [`${beforeTarget} `, { entity: step.entity_id }];
  if (value === undefined) {
    return { detail: action, phrase };
  }
  const request = ` to ${value}`;
  return {
    detail: `${action}${request}`.replaceAll(nbsp, " "),
    phrase: [...phrase, request],
  };
};

/**
 * A linear Step in words, or undefined to show the exact wording. Functions,
 * variables and State reads are Hearth's own bookkeeping and stay exact.
 */
export const plainStep = (
  facts: PlainFacts,
  step: AutomationStep
): StepWording | undefined => {
  switch (step.kind) {
    case "command": {
      const { phrase } = describeCommand(facts, step);
      return phrase ? { phrase } : undefined;
    }
    case "delay": {
      return { phrase: [`Wait ${automationDurationText(step.duration_ms)}`] };
    }
    case "notification": {
      const destination = facts.destinationName(step.destination_id);
      if (
        destination === undefined ||
        step.title === undefined ||
        step.message === undefined
      ) {
        return undefined;
      }
      return {
        phrase: [`Tell ${destination}: `, { quote: step.message }],
        ...(step.title ? { detail: ["Title: ", { quote: step.title }] } : {}),
      };
    }
    case "sub_automation": {
      return { phrase: ["Run ", { automation: step.automation_id }] };
    }
    default: {
      return undefined;
    }
  }
};
