import type { JsonPath } from "../../api/automation-json";
import type {
  AutomationBranchCondition,
  AutomationComparison,
  AutomationStep,
  AutomationTrigger,
  Entity,
  HeldBaselineEvidence,
} from "../../api/types";
import { stateField, resolveQuantity } from "../views/bindings/state-fields";
import { unitConversion } from "../views/bindings/unit-conversion";
import { stateWords } from "../views/bindings/words";
import { playbackWords } from "../views/cards/media-player/words";
import { activityWords, modeWords } from "../views/cards/thermostat/words";
import { automationDurationText } from "./definition-tree";
import { getOperationParametersSchema } from "./operation-parameters";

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
  | { entity: string }
  | { automation: string }
  /** A link to one retained Run or Skip of an Automation. */
  | { history: { automation: string; entry: string; text: string } }
  /** Household-supplied text, such as a notification message, shown in quotes. */
  | { quote: string }
  /** An Automation expression, which has no plain form. */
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
/** Fraction digits for a canonical value whose displayed unit has no conversion. */
const UNSCALED_FRACTION_DIGITS = 6;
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

interface QuantityParts {
  value: number;
  label: string | undefined;
}

/**
 * A canonical number in the Entity's household unit, when the shown unit is
 * the canonical unit or an exact metric rescaling of it (milli-Celsius to
 * Celsius). Definitions hold canonical numbers.
 */
const quantityParts = (
  entity: Entity,
  pointer: string,
  operand: unknown
): QuantityParts | undefined => {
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
  return {
    value,
    label: shown.label || undefined,
  };
};

/** A number at its household precision, grouped as the household writes it. */
const groupedValue = (value: number, digits: number): string =>
  new Intl.NumberFormat(undefined, {
    maximumFractionDigits: digits,
    minimumFractionDigits: 0,
  }).format(value);
/** A number this build cannot place in a unit, still grouped as the household writes it. */
const groupedNumber = (value: number): string =>
  groupedValue(value, UNSCALED_FRACTION_DIGITS);

interface EvidenceQuantity {
  /** The absolute value in the household's displayed unit. */
  absolute: number;
  /** The shown unit's scale, for a difference such as a Baseline spread. */
  scale: number;
  label: string;
  digits: number;
}

/**
 * A canonical evidence number in the household's displayed unit, using the
 * dashboard's own Core conversions. Without a conversion, the number keeps its
 * canonical unit code rather than appearing unitless.
 */
const evidenceQuantity = (
  entity: Entity,
  pointer: string,
  value: number
): EvidenceQuantity | undefined => {
  const field = stateField(sourceOf(entity, pointer));
  if (
    !field ||
    (field.value_type !== "number" && field.value_type !== "integer")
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
  const affine = unitConversion(canonical, shown.unit);
  if (!affine) {
    return {
      absolute: value,
      scale: 1,
      label: canonical,
      digits: UNSCALED_FRACTION_DIGITS,
    };
  }
  return {
    absolute: affine.scale * value + affine.offset,
    scale: affine.scale,
    label: shown.label || shown.unit,
    digits: shown.fraction_digits,
  };
};

/** A canonical operand in words, as "20 °C". */
export const quantityWords = (
  entity: Entity,
  pointer: string,
  operand: unknown
): string | undefined => {
  const parts = quantityParts(entity, pointer, operand);
  return (
    parts &&
    (parts.label ? `${parts.value}${nbsp}${parts.label}` : String(parts.value))
  );
};

/**
 * A canonical reading in words at its household precision, as "2,104 ppm".
 * Evidence uses the household's grouping, unlike a comparison operand.
 */
export const quantityReadingWords = (
  entity: Entity,
  pointer: string,
  value: unknown
): string | undefined => {
  if (typeof value !== "number") {
    return undefined;
  }
  const parts = evidenceQuantity(entity, pointer, value);
  return (
    parts &&
    `${groupedValue(parts.absolute, parts.digits)}${nbsp}${parts.label}`
  );
};

/** A Baseline's center and spread share one unit, as "1,198 ± 104 ppm". */
const baselineSpreadWords = (
  facts: PlainFacts,
  entityId: string | undefined,
  pointer: string,
  center: number,
  spread: number
): string => {
  const entity = entityId ? facts.entity(entityId) : undefined;
  const middle = entity ? evidenceQuantity(entity, pointer, center) : undefined;
  const width = entity ? evidenceQuantity(entity, pointer, spread) : undefined;
  if (middle && width && middle.label === width.label) {
    // The center is absolute (unit offset applies); the spread is a difference.
    const pair = `${groupedValue(middle.absolute, middle.digits)} ± ${groupedValue(
      width.scale * spread,
      width.digits
    )}`;
    return `${pair}${nbsp}${middle.label}`;
  }
  return `${groupedNumber(center)} ± ${groupedNumber(spread)}`;
};

/**
 * The reading, threshold and Baseline a Baseline Trigger decided with, in the
 * field's household unit, as "Reading 2,104 ppm against a threshold of 1,561
 * ppm (Baseline 1,198 ± 104 from 12 earlier days)".
 */
export const baselineEvidenceWords = (
  facts: PlainFacts,
  entityId: string | undefined,
  pointer: string,
  evidence: HeldBaselineEvidence
): string => {
  const entity = entityId ? facts.entity(entityId) : undefined;
  const reading = (value: number) =>
    (entity && quantityReadingWords(entity, pointer, value)) ??
    groupedNumber(value);
  const { baseline } = evidence;
  return `Reading ${reading(evidence.value)} against a threshold of ${reading(
    evidence.threshold
  )} (Baseline ${baselineSpreadWords(
    facts,
    entityId,
    pointer,
    baseline.center,
    baseline.spread
  )} from ${baseline.samples} earlier ${
    baseline.samples === 1 ? "day" : "days"
  })`;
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

/** One comparison against an Entity's State in words, or undefined if not recognised. */
const comparisonPredicate = (
  entity: Entity,
  comparison: AutomationComparison
): Predicate | undefined => {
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

const subject = (entity: string, predicate: Predicate): PlainPart[] =>
  predicate.field ? [{ entity }, ` ${predicate.field}`] : [{ entity }];
const statePhrase = (entity: string, predicate: Predicate): PlainPart[] => [
  ...subject(entity, predicate),
  predicate.negated ? " is not " : " is ",
  predicate.words,
];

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

// Triggers

const isBooleanField = (entity: Entity, pointer: string) =>
  stateField(sourceOf(entity, pointer))?.value_type === "boolean";

/** A change pinned by a previous comparison on the same field, such as "rises above 10 lx". */
const transitionPhrase = (
  entity: Entity,
  predicate: Predicate,
  comparison: AutomationComparison,
  before: AutomationComparison
): Phrase | undefined => {
  const pointer = comparison.value_pointer;
  if (before.value_pointer !== pointer) {
    return undefined;
  }
  const who = subject(entity.id, predicate);
  if (valueWords(entity, pointer, comparison.operand) !== undefined) {
    const leaves =
      before.operator === "ne" &&
      comparison.operator === "eq" &&
      JSON.stringify(before.operand) === JSON.stringify(comparison.operand);
    const verb = isBooleanField(entity, pointer) ? "turns" : "becomes";
    return leaves ? [...who, ` ${verb} ${predicate.words}`] : undefined;
  }
  const quantity = quantityWords(entity, pointer, comparison.operand);
  if (!quantity || before.operand !== comparison.operand) {
    return undefined;
  }
  if (before.operator === "lte" && comparison.operator === "gt") {
    return [...who, ` rises above ${quantity}`];
  }
  if (before.operator === "gte" && comparison.operator === "lt") {
    return [...who, ` drops below ${quantity}`];
  }
  return undefined;
};

/** A matching report of the whole State, without a previous comparison. */
const reportPhrase = (
  entity: Entity,
  predicate: Predicate,
  comparison: AutomationComparison,
  unchanged: boolean
): Phrase | undefined => {
  const pointer = comparison.value_pointer;
  const who: PlainPart = { entity: entity.id };
  if (pointer !== "") {
    // An applied report can change another field while this one stays put.
    return undefined;
  }
  if (unchanged) {
    return [who, ` reports ${predicate.words}`];
  }
  if (
    comparison.operator === "eq" &&
    valueWords(entity, pointer, comparison.operand) !== undefined
  ) {
    const verb = isBooleanField(entity, pointer) ? "turns" : "becomes";
    return [who, ` ${verb} ${predicate.words}`];
  }
  return [who, ` changes and is ${predicate.words}`];
};

/**
 * An Observation Trigger. An `applied` report changed the State, so a
 * comparison on the whole State reads as a change to it; `unchanged` reports
 * read as reports; a field inside a composite State needs a previous
 * comparison to pin the change.
 */
const observationPhrase = (
  facts: PlainFacts,
  trigger: Extract<AutomationTrigger, { kind: "observation" }>
): Phrase | undefined => {
  const entity = facts.entity(trigger.entity_id);
  const dispositions = new Set(trigger.dispositions);
  const unchanged = dispositions.has("unchanged");
  if (!entity || !dispositions.has("applied")) {
    return undefined;
  }
  const current = trigger.comparisons ?? [];
  const previous = trigger.previous_comparisons ?? [];
  if (current.length === 0 && previous.length === 0) {
    const who: PlainPart = { entity: entity.id };
    return unchanged ? [who, " reports a reading"] : [who, " changes"];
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
    return reportPhrase(entity, predicate, comparison, unchanged);
  }
  return unchanged
    ? undefined
    : transitionPhrase(entity, predicate, comparison, previous[0]);
};

/** A Trigger in words, without a leading "when", or undefined if not recognised. */
export const plainTrigger = (
  facts: PlainFacts,
  trigger: AutomationTrigger
): Phrase | undefined => {
  switch (trigger.kind) {
    case "cron": {
      const schedule = plainSchedule(trigger.expression);
      return schedule === undefined ? undefined : [schedule];
    }
    case "entity_event": {
      return [
        { entity: trigger.entity_id },
        " sends ",
        { quote: trigger.event_name.replaceAll(/[_-]+/gu, " ") },
      ];
    }
    case "held_state": {
      const entity = facts.entity(trigger.entity_id);
      if (!entity) {
        return undefined;
      }
      const predicates = trigger.comparisons.map((comparison) =>
        comparisonPredicate(entity, comparison)
      );
      if (
        predicates.some(
          (predicate) =>
            !predicate ||
            predicate.negated ||
            predicate.field !== predicates[0]?.field
        )
      ) {
        return undefined;
      }
      const recognised = predicates as Predicate[];
      return [
        ...subject(trigger.entity_id, recognised[0]),
        ` has been ${list(
          recognised.map((predicate) => predicate.words),
          "and"
        )} for ${automationDurationText(trigger.for_seconds * 1000)}`,
      ];
    }
    case "held_availability": {
      const entity = facts.entity(trigger.entity_id);
      if (!entity || trigger.statuses.length === 0) {
        return undefined;
      }
      return [
        { entity: trigger.entity_id },
        ` has been ${list(trigger.statuses, "or")} for ${automationDurationText(
          trigger.for_seconds * 1000
        )}`,
      ];
    }
    case "held_baseline": {
      const entity = facts.entity(trigger.entity_id);
      if (!entity) {
        return undefined;
      }
      const field = stateField(sourceOf(entity, trigger.value_pointer));
      if (
        !field ||
        (field.value_type !== "number" && field.value_type !== "integer")
      ) {
        return undefined;
      }
      const name = trigger.value_pointer
        ? fieldWords(trigger.value_pointer)
        : undefined;
      return [
        { entity: trigger.entity_id },
        ...(name ? [` ${name}`] : []),
        ` has stayed more than ${trigger.deviations} deviations ${
          trigger.direction === "above" ? "above" : "below"
        } its Baseline for ${automationDurationText(trigger.for_seconds * 1000)}`,
      ];
    }
    case "observation": {
      return observationPhrase(facts, trigger);
    }
    default: {
      return undefined;
    }
  }
};

// Conditions

const composite = (condition: AutomationBranchCondition) =>
  condition.kind === "all" ||
  condition.kind === "any" ||
  condition.kind === "not";
const joinPhrases = (phrases: Phrase[], separator: string): PlainPart[] =>
  phrases.flatMap((phrase, index) =>
    index === 0 ? [...phrase] : [separator, ...phrase]
  );

/**
 * A Condition in words. Unrecognised leaves become exact parts in place, so a
 * composite stays plain around them. `triggers` lets a Trigger Condition name
 * the Triggers it refers to.
 */
export const plainCondition = (
  facts: PlainFacts,
  condition: AutomationBranchCondition,
  path: JsonPath,
  triggers: readonly AutomationTrigger[]
): Phrase => {
  const exact: Phrase = [{ exactCondition: condition, path }];
  const child = (value: AutomationBranchCondition, at: JsonPath): Phrase => {
    const phrase = plainCondition(facts, value, at, triggers);
    return composite(value) ? ["(", ...phrase, ")"] : phrase;
  };
  switch (condition.kind) {
    case "entity_state": {
      const entity = facts.entity(condition.entity_id);
      const predicate = entity && comparisonPredicate(entity, condition);
      if (!predicate) {
        return exact;
      }
      return condition.max_age_seconds === undefined
        ? statePhrase(condition.entity_id, predicate)
        : [
            ...statePhrase(condition.entity_id, predicate),
            ` (reading at most ${automationDurationText(condition.max_age_seconds * 1000)} old)`,
          ];
    }
    case "expression": {
      return [{ expression: condition.expr }];
    }
    case "trigger": {
      const indices = condition.trigger_ids.map((id) =>
        triggers.findIndex((trigger) => trigger.id === id)
      );
      if (indices.includes(-1)) {
        return exact;
      }
      const phrases = indices.map(
        (index): Phrase =>
          plainTrigger(facts, triggers[index]) ?? [
            { exactTrigger: triggers[index], path: ["triggers", index] },
          ]
      );
      return ["started by ", ...joinPhrases(phrases, " or ")];
    }
    case "all":
    case "any": {
      const children = condition.children.map((value, index) =>
        child(value, [...path, "children", index])
      );
      if (children.length === 1) {
        return children[0];
      }
      const word = condition.kind === "all" ? "and" : "or";
      return children.length === 2
        ? joinPhrases(children, ` ${word} `)
        : [
            condition.kind === "all" ? "all of these: " : "any of these: ",
            ...joinPhrases(children, "; "),
          ];
    }
    case "not": {
      const inner = condition.child;
      if (inner.kind === "any") {
        return [
          "none of these: ",
          ...joinPhrases(
            inner.children.map((value, index) =>
              child(value, [...path, "child", "children", index])
            ),
            "; "
          ),
        ];
      }
      if (
        inner.kind === "entity_state" &&
        inner.max_age_seconds === undefined
      ) {
        const entity = facts.entity(inner.entity_id);
        const predicate = entity && comparisonPredicate(entity, inner);
        if (predicate) {
          return statePhrase(inner.entity_id, {
            ...predicate,
            negated: !predicate.negated,
          });
        }
      }
      return ["not ", ...child(inner, [...path, "child"])];
    }
    default: {
      return exact;
    }
  }
};

// Steps

export interface StepWording {
  phrase: Phrase;
  /** Secondary words shown under the phrase, such as a notification's title. */
  detail?: Phrase;
}

type Parameters = Record<string, unknown>;
type CommandRule = (
  who: PlainPart,
  parameters: Parameters,
  entity: Entity
) => Phrase | undefined;

const exactlyKeys = (parameters: Parameters, keys: string[]) =>
  Object.keys(parameters).toSorted().join(",") === keys.toSorted().join(",");
/** The only parameter, when the parameters hold exactly that one key. */
const only = (parameters: Parameters, key: string) =>
  exactlyKeys(parameters, [key]) ? parameters[key] : undefined;
const noParameters =
  (words: (who: PlainPart) => Phrase): CommandRule =>
  (who, parameters) =>
    exactlyKeys(parameters, []) ? words(who) : undefined;
const choice =
  (key: string, verbs: Record<string, string>): CommandRule =>
  (who, parameters) => {
    const value = only(parameters, key);
    return typeof value === "string" && Object.hasOwn(verbs, value)
      ? [verbs[value], who]
      : undefined;
  };
const toggle =
  (key: string, on: string, off: string): CommandRule =>
  (who, parameters) => {
    const value = only(parameters, key);
    if (typeof value !== "boolean") {
      return;
    }
    return [value ? on : off, who];
  };
const percent =
  (key: string, before: string, after = ""): CommandRule =>
  (who, parameters) => {
    const value = only(parameters, key);
    return typeof value === "number"
      ? [before, who, ` to ${value}${nbsp}%${after}`]
      : undefined;
  };
const text =
  (
    key: string,
    before: string,
    words = (value: string) => value
  ): CommandRule =>
  (who, parameters) => {
    const value = only(parameters, key);
    return typeof value === "string"
      ? [before, who, ` to ${words(value)}`]
      : undefined;
  };

const coverPosition: CommandRule = (who, parameters) => {
  const position = only(parameters, "position");
  if (!Number.isInteger(position)) {
    return;
  }
  if (position === 0) {
    return ["Close ", who];
  }
  return position === 100
    ? ["Open ", who]
    : ["Set ", who, ` to ${String(position)}${nbsp}% open`];
};
const thermostatMode: CommandRule = (who, parameters) => {
  const mode = only(parameters, "mode");
  return typeof mode === "string" && Object.hasOwn(modeWords, mode)
    ? [
        "Set ",
        who,
        ` to ${lowerFirst(modeWords[mode as keyof typeof modeWords])}`,
      ]
    : undefined;
};
const thermostatTarget: CommandRule = (who, parameters, entity) => {
  const target = quantityWords(
    entity,
    "/target_temperature",
    only(parameters, "temperature")
  );
  return target ? ["Set ", who, ` to ${target}`] : undefined;
};
const thermostatRange: CommandRule = (who, parameters, entity) => {
  if (!exactlyKeys(parameters, ["low", "high"])) {
    return;
  }
  const low = quantityWords(entity, "/target_temperature_low", parameters.low);
  const high = quantityWords(
    entity,
    "/target_temperature_high",
    parameters.high
  );
  // Low is the heating target and high the cooling target.
  return low && high
    ? ["Set ", who, ` to heat at ${low} and cool at ${high}`]
    : undefined;
};

/** Command wording by Entity type and Operation, as the operation-parameter catalog defines them. */
const commandRules: Record<string, CommandRule> = {
  "hearth.power/v1 set": toggle("value", "Turn on ", "Turn off "),
  "hearth.lock/v1 set": choice("value", {
    locked: "Lock ",
    unlocked: "Unlock ",
  }),
  "hearth.brightness/v1 set": percent("value", "Set "),
  "hearth.cover/v1 set": coverPosition,
  "hearth.cover/v1 stop": noParameters((who) => ["Stop ", who]),
  "hearth.enumsetting/v1 set": text("value", "Set "),
  "hearth.mediaplayer/v1 set_playback": choice("state", {
    playing: "Play ",
    paused: "Pause ",
    idle: "Stop ",
  }),
  "hearth.mediaplayer/v1 set_volume": percent("percent", "Set the volume of "),
  "hearth.mediaplayer/v1 set_muted": toggle("muted", "Mute ", "Unmute "),
  "hearth.mediaplayer/v1 next_track": noParameters((who) => [
    "Skip to the next track on ",
    who,
  ]),
  "hearth.mediaplayer/v1 previous_track": noParameters((who) => [
    "Go back a track on ",
    who,
  ]),
  "hearth.thermostat/v1 set_mode": thermostatMode,
  "hearth.thermostat/v1 set_target": thermostatTarget,
  "hearth.thermostat/v1 set_range": thermostatRange,
  "hearth.thermostat/v1 set_humidity": percent(
    "humidity",
    "Set the humidity target of "
  ),
  "hearth.thermostat/v1 set_fan_mode": text("fan_mode", "Set the fan of "),
};

/** A Command in words by Entity type and Operation, or undefined if not recognised. */
const commandPhrase = (
  entity: Entity,
  operation: string,
  parameters: Parameters
): Phrase | undefined => {
  const rule = commandRules[`${entity.type} ${operation}`];
  if (!rule || !getOperationParametersSchema(entity.type, operation)) {
    return undefined;
  }
  return rule({ entity: entity.id }, parameters, entity);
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
      const entity = facts.entity(step.entity_id);
      if (!entity || step.parameters === undefined) {
        return undefined;
      }
      const phrase = commandPhrase(entity, step.operation, step.parameters);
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
