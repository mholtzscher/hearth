import { automationJsonFieldSource } from "../../../api/automation-json";
import type { JsonPath } from "../../../api/automation-json";
import type {
  AutomationBranchCondition,
  AutomationComparison,
  AutomationSequenceStage,
  AutomationObservationTrigger,
  AutomationStep,
  AutomationTrigger,
  Entity,
} from "../../../api/types";
import { zonedClock } from "../../../lib/zoned-time";
import {
  isQuantityField,
  resolveQuantity,
} from "../../views/bindings/state-fields";
import { automationDurationText } from "../definition-tree";
import type { GraphLinearStep } from "../graph/graph-model";
import { phraseText } from "../plain-run-wording";
import {
  describeCommand,
  describeCondition,
  exactValue,
  plainSchedule,
  plainStep,
  readingLabel,
  sentence,
  unsafeNumber,
} from "../plain-wording";
import type { Description, Phrase, PlainFacts } from "../plain-wording";
import {
  canonicalNumber,
  compatible,
  displayNumber,
  eventSource,
  readingsFor,
  words,
} from "../reading-values";
import type { Reading } from "../reading-values";
import { isSwitch, transition } from "../trigger-draft";
import { scheduleParts, weekdayNames } from "../trigger-schedule-values";
import { binaryLabel, binaryReading } from "./binary-trigger-wording";
import type { FlowFacts } from "./flow-facts";

export interface FlowSummary {
  subject: string;
  detail?: string;
  code?: boolean;
  parts?: { part: Phrase[number]; text: string }[];
}

interface Named {
  id: string;
  name: string;
}

/** Keep unique names short. Prefer the Device to an ID for identical names. */
const reference = <T extends Named>(
  items: readonly T[],
  id: string,
  fallback?: string,
  qualifier?: (item: T) => string | undefined
): FlowSummary => {
  const item = items.find((candidate) => candidate.id === id);
  if (!item?.name) {
    return { subject: fallback ?? id, code: true };
  }
  const peers = items.filter(
    (other) => other.id !== id && other.name === item.name
  );
  if (!peers.length) {
    return { subject: item.name };
  }
  const extra = qualifier?.(item);
  const unique = extra && peers.every((peer) => qualifier?.(peer) !== extra);
  if (unique) {
    return { subject: `${extra} (${item.name})` };
  }
  return { subject: `${item.name} (${fallback ?? id})` };
};

const literal = (value: unknown): string => {
  if (Array.isArray(value)) {
    return `[${value.length} items]`;
  }
  if (value !== null && typeof value === "object") {
    return `{${Object.keys(value).length} fields}`;
  }
  if (unsafeNumber(value)) {
    return exactValue;
  }
  return typeof value === "string" ? JSON.stringify(value) : String(value);
};

// Format a single household wall-clock time without shifting it to browser time.
const scheduleSentence = (expression: string) => {
  const schedule = scheduleParts(expression);
  if (schedule.repeat === "advanced") {
    return;
  }
  const [hour, minute] = schedule.time.split(":").map(Number);
  const time = Date.UTC(2026, 0, 1, hour, minute);
  const start = `it's ${zonedClock(time, "UTC")}`;
  if (schedule.repeat === "daily") {
    return `${start} every day`;
  }
  if (schedule.repeat === "selected") {
    const names = schedule.days.map((day) => weekdayNames[day]);
    return `${start} on ${new Intl.ListFormat("en").format(names)}`;
  }
  return `${start} on ${schedule.repeat}`;
};

const symbols = { eq: "=", ne: "≠", gt: ">", gte: "≥", lt: "<", lte: "≤" };
const relations = {
  eq: "",
  ne: "not ",
  gt: "above ",
  gte: "at least ",
  lt: "below ",
  lte: "at most ",
};

const canonicalUnit = (reading: Reading | undefined, entity?: Entity) => {
  if (reading?.quantity) {
    return reading.quantity.unit;
  }
  if (!reading || !isQuantityField(reading.field)) {
    return;
  }
  // The source unit may still be known without a household conversion.
  try {
    return resolveQuantity(reading.field, entity?.support).unit;
  } catch {
    // An unrecognized quantity has no safe unit label.
  }
};

const withUnit = (value: string, unit?: string) =>
  unit ? `${value} ${unit}` : value;

const displayOperand = (
  reading: Reading | undefined,
  test: AutomationComparison,
  token: string,
  power: boolean
) => {
  if (!reading || !compatible(reading, test, token)) {
    return;
  }
  if (reading.quantity) {
    const shown = displayNumber(token, reading.quantity);
    if (shown && canonicalNumber(shown, reading) !== undefined) {
      return withUnit(shown, reading.quantity.label);
    }
    return;
  }
  if (power) {
    return test.operand ? "on" : "off";
  }
  return token;
};

const predicate = (
  entity: Entity | undefined,
  readings: Reading[],
  test: AutomationComparison
) => {
  const { value_pointer: path, operator, operand } = test;
  const reading = readings.find((item) => item.path === path);
  const field = path
    ? (reading?.label.toLowerCase() ?? "unavailable reading")
    : "";
  const prefix = field ? `${field} ` : "";
  const token = automationJsonFieldSource(test, "operand") ?? literal(operand);
  const power = !path && entity !== undefined && isSwitch(entity);
  const value = displayOperand(reading, test, token, power);
  const unit =
    typeof operand === "number" && token !== exactValue
      ? canonicalUnit(reading, entity)
      : undefined;
  const raw = withUnit(token, unit);
  const technical = (canonical: boolean) => {
    if (operand !== null && typeof operand === "object") {
      return `${prefix}Saved comparison`;
    }
    const shown = canonical || power ? raw : (value ?? raw);
    return `${field || "value"} ${symbols[operator]} ${shown}`;
  };
  return {
    draft: { pointer: path, operator, operandSource: token },
    needsCanonical: typeof operand === "number" && value === undefined,
    power,
    prefix,
    value,
    technical,
    words: value === undefined ? undefined : relations[operator] + value,
  };
};

type Predicate = ReturnType<typeof predicate>;

const transitionDetail = (before: Predicate, now: Predicate) => {
  if (before.value === undefined || now.value === undefined) {
    return;
  }
  const match = transition(before.draft, now.draft, now.power);
  if (match === "on" || match === "off") {
    return `turns ${match}`;
  }
  if (match) {
    const verb = match === "rise" ? "rises above" : "drops below";
    return `${now.prefix}${verb} ${now.value}`;
  }
};

const criteria = (tests: Predicate[], canonical = false) =>
  tests.flatMap((test, index): Phrase => {
    const value = { expression: test.technical(canonical) };
    return index === 0 ? [value] : [" ", { keyword: "and" }, " ", value];
  });

const reportDetail = (
  trigger: AutomationObservationTrigger,
  current: Predicate[],
  previous: Predicate[]
): Phrase => {
  const single = current.length === 1 ? current[0] : undefined;
  const applied = trigger.dispositions.includes("applied");
  const repeats = trigger.dispositions.includes("unchanged");
  if (applied && !repeats && single && previous.length === 1) {
    const change = transitionDetail(previous[0], single);
    if (change) {
      return [change];
    }
  }
  if (applied && repeats && !previous.length && single?.words) {
    return [
      {
        expression: `${single.prefix}reports ${single.words}, including repeats`,
      },
    ];
  }
  let report = "reports an unchanged State";
  if (applied && repeats) {
    report = "reports a reading, including repeats";
  } else if (applied) {
    report = previous.length
      ? "reports a change to the whole State"
      : "reports for the first time or its whole State changes";
  }
  // Keep both thresholds in canonical units if either cannot be converted.
  const canonical = [...current, ...previous].some(
    (item) => item.needsCanonical
  );
  const detail: Phrase[number][] = [report];
  if (current.length) {
    detail.push(" · ", ...criteria(current, canonical));
  }
  if (previous.length) {
    detail.push(
      " · ",
      { keyword: "previously" },
      " ",
      ...criteria(previous, canonical)
    );
  }
  return detail;
};

const readingDetail = (
  entity: Entity | undefined,
  trigger: AutomationObservationTrigger | AutomationSequenceStage,
  binary?: ReturnType<typeof binaryReading>
): Phrase => {
  if (binary?.edge) {
    return [binary.edge.action];
  }
  const readings = readingsFor(entity);
  const describe = (test: AutomationComparison) =>
    predicate(entity, readings, test);
  const current = trigger.comparisons?.map(describe) ?? [];
  if ("for_seconds" in trigger) {
    const duration = ` for ${automationDurationText(trigger.for_seconds * 1000)}`;
    if (binary) {
      return [{ expression: `Stays ${binary.state}` }, duration];
    }
    const single = current.length === 1 ? current[0] : undefined;
    const held = single?.words
      ? [{ expression: `${single.prefix}stays ${single.words}` }]
      : criteria(current);
    return [...held, duration];
  }

  const previous = trigger.previous_comparisons?.map(describe) ?? [];
  if (binary) {
    current[0].words = binary.state;
    current[0].technical = () => binary.state;
    const before = binary.previous;
    if (before) {
      previous[0].technical = () => before;
    }
  }
  return reportDetail(trigger, current, previous);
};

const sequenceLimit = (seconds?: number) =>
  seconds ? ` within ${automationDurationText(seconds * 1000)} of stage 1` : "";

const eventDetail = (name: string) => `sends “${words(name)}”`;

/** Plain household wording from the read view, with a terse exact fallback. */
export const flowSummaries = (
  facts: FlowFacts,
  referenceMode: "exact" | "names" = "exact"
) => {
  const namesOnly = referenceMode === "names";
  const plain: PlainFacts = {
    entity: (id) => facts.entities.find((item) => item.id === id),
    destinationName: (id) => {
      const destination = reference(facts.destinations, id);
      return destination.code ? undefined : destination.subject;
    },
  };
  const deviceName = (item: Entity) =>
    facts.devices.find((device) => device.id === item.device_id)?.name;
  const entity = (id: string) =>
    reference(facts.entities, id, namesOnly ? "Device" : undefined, deviceName);

  // An event source's own name, such as "Action", rarely says which button it
  // is. Name its Device, adding the source's name only to tell apart several
  // sources on one Device.
  const sources = facts.entities.filter(eventSource);
  const eventLabel = (source: Entity) => {
    const device = deviceName(source);
    if (!device) {
      return;
    }
    const channels = sources.some(
      (peer) => peer.id !== source.id && peer.device_id === source.device_id
    );
    return channels ? `${device} (${source.name})` : device;
  };
  const eventSubject = (id: string): FlowSummary => {
    const source = sources.find((item) => item.id === id);
    const label = source && eventLabel(source);
    const ambiguous = sources.some(
      (peer) => peer.id !== id && eventLabel(peer) === label
    );
    return label && !ambiguous ? { subject: label } : entity(id);
  };

  const text = (phrase: Phrase) =>
    phraseText(
      phrase,
      (id) => eventSubject(id).subject,
      (id) => reference(facts.automations, id).subject
    );

  const card = (description: Description): FlowSummary => {
    if ("entity" in description) {
      return {
        ...entity(description.entity),
        detail: text(description.detail),
      };
    }
    const subject = text(description.phrase);
    return description.code ? { subject, code: true } : { subject };
  };

  const canvasReading = (
    trigger: AutomationObservationTrigger | AutomationSequenceStage
  ) => {
    const sensor = plain.entity(trigger.entity_id);
    const binary = binaryReading(sensor, trigger);
    const label = sensor && binary && binaryLabel(facts, sensor);
    const subject = label ?? entity(trigger.entity_id).subject;
    const detail = readingDetail(sensor, trigger, binary);
    return { subject, binary, detail, part: { entity: trigger.entity_id } };
  };

  const canvasTrigger = (trigger: AutomationTrigger) => {
    if (trigger.kind === "observation") {
      const reading = canvasReading(trigger);
      if (!reading.binary) {
        return;
      }
      const { subject, detail, part, binary } = reading;
      const event = binary.edge ? [binary.edge.event] : detail;
      return {
        summary: { subject, detail: text(detail) },
        phrase: [part, " ", ...event],
        labels: new Map([[part, subject]]),
      };
    }
    if (trigger.kind !== "sequence") {
      return;
    }
    const stages = trigger.stages.map(canvasReading);
    if (!stages.some((stage) => stage.binary)) {
      return;
    }
    const [first] = stages;
    const sameBinarySensor = stages.every(
      (stage) => stage.binary && stage.part.entity === first.part.entity
    );
    const limit = sequenceLimit(trigger.within_seconds);
    const labels = new Map(stages.map(({ part, subject }) => [part, subject]));
    const phrase: Phrase[number][] = [];
    const details = stages.map(({ part, subject, binary, detail }, index) => {
      if (index) {
        phrase.push(" → ");
      }
      if (!sameBinarySensor || !index) {
        phrase.push(part, " ");
      }
      if (!binary) {
        phrase.push(...detail);
        return `${subject} ${text(detail)}`;
      }
      const { state } = binary;
      const duration = detail.slice(1);
      phrase.push(state, ...duration);
      const title = state.charAt(0).toUpperCase() + state.slice(1);
      return `${sameBinarySensor ? title : `${subject} ${state}`}${text(duration)}`;
    });
    phrase.push(limit);
    const summary = {
      subject: sameBinarySensor
        ? first.subject
        : `${stages.length} stages finish in order`,
      detail:
        (stages.length === 1 ? text(first.detail) : details.join(" → ")) +
        limit,
    };
    return { summary, phrase, labels };
  };

  const triggerCard = (
    trigger: AutomationTrigger,
    canvas = false
  ): FlowSummary => {
    const wording = canvas && canvasTrigger(trigger);
    if (wording) {
      return wording.summary;
    }
    if (trigger.kind === "sequence") {
      if (trigger.stages.length === 1) {
        const [stage] = trigger.stages;
        return {
          ...entity(stage.entity_id),
          detail: text(readingDetail(plain.entity(stage.entity_id), stage)),
        };
      }
      const detail = trigger.stages
        .map(
          (stage) =>
            `${entity(stage.entity_id).subject} ${text(readingDetail(plain.entity(stage.entity_id), stage))}`
        )
        .join(", then ");
      const limit = sequenceLimit(trigger.within_seconds);
      return {
        subject: `${trigger.stages.length} stages finish in order${limit}`,
        detail,
      };
    }
    if (trigger.kind === "cron") {
      // The save dialog lists standalone changes; the flow completes “When …”.
      const schedule = namesOnly
        ? undefined
        : scheduleSentence(trigger.expression);
      if (schedule) {
        return { subject: schedule };
      }
      const subject = plainSchedule(trigger.expression);
      if (!subject) {
        return { subject: trigger.expression, code: true };
      }
      return { subject: subject.charAt(0).toUpperCase() + subject.slice(1) };
    }
    if (trigger.kind === "entity_event") {
      return {
        ...eventSubject(trigger.entity_id),
        detail: eventDetail(trigger.event_name),
      };
    }
    return {
      ...entity(trigger.entity_id),
      detail: text(readingDetail(plain.entity(trigger.entity_id), trigger)),
    };
  };

  const inlineTrigger = (trigger: AutomationTrigger): Phrase => {
    if (trigger.kind === "sequence") {
      if (trigger.stages.length === 1) {
        const [stage] = trigger.stages;
        return [
          { entity: stage.entity_id },
          " ",
          ...readingDetail(plain.entity(stage.entity_id), stage),
        ];
      }
      const { subject, detail } = triggerCard(trigger);
      return [`${subject}: ${detail}`];
    }
    if (trigger.kind === "cron") {
      return [{ expression: triggerCard(trigger).subject }];
    }
    const detail =
      trigger.kind === "entity_event"
        ? [eventDetail(trigger.event_name)]
        : readingDetail(plain.entity(trigger.entity_id), trigger);
    return [{ entity: trigger.entity_id }, " ", ...detail];
  };

  // Label specific Phrase parts so State conditions for the same Entity keep
  // their usual wording, even alongside a Trigger reference.
  const triggerReferences = (triggers: readonly AutomationTrigger[]) => {
    const readings = new Map<
      AutomationTrigger,
      ReturnType<typeof canvasTrigger>
    >();
    const labels = new Map<Phrase[number], string>();
    const counts = new Map<string, number>();
    const render = (part: Phrase[number]) => labels.get(part) ?? text([part]);
    for (const trigger of triggers) {
      const reading = canvasTrigger(trigger);
      if (reading) {
        readings.set(trigger, reading);
        for (const [part, label] of reading.labels) {
          labels.set(part, label);
        }
        const key = reading.phrase.map(render).join("");
        counts.set(key, (counts.get(key) ?? 0) + 1);
      }
    }
    const describe = (trigger: AutomationTrigger): Phrase => {
      const reading = readings.get(trigger);
      if (!reading) {
        return inlineTrigger(trigger);
      }
      const key = reading.phrase.map(render).join("");
      return counts.get(key) === 1 ? reading.phrase : [trigger.id];
    };
    return { describe, render, labels };
  };

  const conditionCard = (
    condition: AutomationBranchCondition,
    path: JsonPath,
    triggers: readonly AutomationTrigger[],
    canvas = false
  ): FlowSummary => {
    let references: ReturnType<typeof triggerReferences> | undefined;
    const describe = (trigger: AutomationTrigger) => {
      references ??= triggerReferences(triggers);
      return references.describe(trigger);
    };
    const description = describeCondition(
      plain,
      condition,
      path,
      triggers,
      namesOnly ? "names" : "inline",
      canvas ? describe : inlineTrigger
    );
    const summary = card(description);
    if (summary.code) {
      return summary;
    }
    const parts = sentence(description).map((part) => ({
      part,
      text: references?.render(part) ?? text([part]),
    }));
    // describeCondition emits one keyword before each resolved Trigger group.
    let prefix: (typeof parts)[number] | undefined;
    for (const item of parts) {
      const { part } = item;
      if (
        typeof part !== "string" &&
        "keyword" in part &&
        part.keyword === "started by"
      ) {
        prefix = item;
      }
      if (prefix && references?.labels.has(part)) {
        prefix.text = "Started by:";
        prefix = undefined;
      }
    }
    if (references?.labels.size && "phrase" in description) {
      return { subject: parts.map((item) => item.text).join(""), parts };
    }
    return { ...summary, parts };
  };

  const stepCard = (step: AutomationStep): FlowSummary => {
    switch (step.kind) {
      case "command": {
        return {
          ...entity(step.entity_id),
          detail:
            namesOnly && step.parameters_expr !== undefined
              ? "Parameters from expression"
              : describeCommand(plain, step).detail,
        };
      }
      case "delay": {
        return { subject: automationDurationText(step.duration_ms) };
      }
      case "notification": {
        return {
          ...reference(facts.destinations, step.destination_id),
          detail: step.message ?? `Message from ${step.message_expr}`,
        };
      }
      case "sub_automation": {
        return {
          ...reference(
            facts.automations,
            step.automation_id,
            namesOnly ? "Automation" : undefined
          ),
          detail: "Waits for success",
        };
      }
      case "function": {
        const count = Object.keys(step.arguments ?? {}).length;
        return {
          subject: step.function_key,
          code: true,
          detail:
            step.arguments_expr === undefined
              ? `${count} ${count === 1 ? "argument" : "arguments"}`
              : `Arguments from ${step.arguments_expr}`,
        };
      }
      case "set_variables": {
        const assignments = step.assignments ?? {};
        const lines = [
          ...Object.entries(assignments).map(([key, value]) => {
            const source =
              typeof value === "number"
                ? automationJsonFieldSource(assignments, key)
                : undefined;
            return `${key} = ${source ?? literal(value)}`;
          }),
          ...Object.entries(step.assignments_expr ?? {}).map(
            ([key, expression]) => `${key} = ${expression}`
          ),
        ];
        return { subject: lines.join("\n"), code: true };
      }
      case "read_state": {
        return {
          ...entity(step.entity_id),
          detail: step.value_pointer
            ? readingLabel(plain.entity(step.entity_id), step.value_pointer)
            : "Whole state",
        };
      }
      case "if": {
        return conditionCard(step.conditions, [], []);
      }
      case "choose": {
        return { subject: "First matching path" };
      }
      default: {
        return { subject: "Step" };
      }
    }
  };

  const stepTitle = (step: GraphLinearStep): string => {
    const wording = plainStep(plain, step);
    if (wording) {
      return text(wording.phrase);
    }
    switch (step.kind) {
      case "command": {
        return `${step.operation} ${entity(step.entity_id).subject}`;
      }
      case "notification": {
        return `Notify: ${step.message ?? step.message_expr ?? ""}`;
      }
      case "function": {
        return `Call ${step.function_key}`;
      }
      case "set_variables": {
        return `Set ${Object.keys({ ...step.assignments, ...step.assignments_expr }).join(", ")}`;
      }
      case "read_state": {
        return `Read ${entity(step.entity_id).subject}`;
      }
      default: {
        return stepCard(step).subject;
      }
    }
  };

  return { facts, triggerCard, conditionCard, stepCard, step: stepTitle };
};

export type FlowWords = ReturnType<typeof flowSummaries>;
