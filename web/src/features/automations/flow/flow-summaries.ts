import { automationJsonFieldSource } from "../../../api/automation-json";
import type { JsonPath } from "../../../api/automation-json";
import type {
  AutomationBranchCondition,
  AutomationCommandStep,
  AutomationComparison,
  AutomationObservationTrigger,
  AutomationStep,
  AutomationTrigger,
  Entity,
} from "../../../api/types";
import { stateField } from "../../views/bindings/state-fields";
import { automationDurationText } from "../definition-tree";
import { phraseText } from "../plain-run-wording";
import {
  needsExactOperand,
  plainCondition,
  plainStep,
  plainTrigger,
  quantityWords,
} from "../plain-wording";
import type { Phrase, PlainFacts, PlainPart } from "../plain-wording";
import type { FlowFacts } from "./flow-words";

export interface FlowSummary {
  subject: string;
  detail?: string;
  code?: boolean;
}

interface Named {
  id: string;
  name: string;
}

/** Keep unique names short. Prefer the Device to an ID for identical names. */
const reference = <T extends Named>(
  items: readonly T[],
  id: string,
  qualifier?: (item: T) => string | undefined
): FlowSummary => {
  const item = items.find((candidate) => candidate.id === id);
  if (!item?.name) {
    return { subject: id, code: true };
  }
  const peers = items.filter(
    (other) => other.id !== id && other.name === item.name
  );
  if (!peers.length) {
    return { subject: item.name };
  }
  const extra = qualifier?.(item);
  const unique = extra && peers.every((peer) => qualifier?.(peer) !== extra);
  return { subject: `${item.name} (${unique ? extra : id})` };
};

// The inspector has the source tokens. A parsed integer may already be rounded.
const exactValue = "See exact value in inspector";
const unsafeNumber = (value: unknown) =>
  typeof value === "number" && Math.abs(value) > Number.MAX_SAFE_INTEGER;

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

const operators = { eq: "=", ne: "≠", lt: "<", lte: "≤", gt: ">", gte: "≥" };

const criteria = (
  entity: Entity | undefined,
  comparisons: AutomationComparison[] = []
) =>
  comparisons
    .map((comparison) => {
      const { value_pointer: pointer, operator, operand } = comparison;
      const prefix = `${pointer || "value"} ${operators[operator]}`;
      if (needsExactOperand(comparison)) {
        const source = automationJsonFieldSource(comparison, "operand");
        const exact =
          source ??
          (unsafeNumber(operand) ? exactValue : JSON.stringify(operand));
        return `${prefix} ${exact}`;
      }
      const quantity = entity && quantityWords(entity, pointer, operand);
      return `${prefix} ${quantity ?? literal(operand)}`;
    })
    .join(" and ");

// For booleans only, "previous = false" means "previous ≠ true".
// Let plainTrigger verify the field, disposition and transition as usual.
const transition = (trigger: AutomationObservationTrigger) => {
  const [before, ...others] = trigger.previous_comparisons ?? [];
  if (
    others.length ||
    before?.operator !== "eq" ||
    typeof before.operand !== "boolean"
  ) {
    return trigger;
  }
  return {
    ...trigger,
    previous_comparisons: [
      { ...before, operator: "ne" as const, operand: !before.operand },
    ],
  };
};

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
  const now = criteria(exact ? undefined : entity, trigger.comparisons);
  const before = criteria(
    exact ? undefined : entity,
    trigger.previous_comparisons
  );
  return [report, now, before && `previously ${before}`]
    .filter(Boolean)
    .join(" · ");
};

/** Some command verbs take a trailing preposition in a full sentence. */
const cardVerbs: Record<string, string> = {
  set_volume: "Set volume",
  set_humidity: "Set humidity target",
  set_fan_mode: "Set fan",
  next_track: "Skip to the next track",
  previous_track: "Go back a track",
};

const commandAction = (plain: PlainFacts, step: AutomationCommandStep) => {
  const entity = plain.entity(step.entity_id);
  if (step.parameters && Object.values(step.parameters).some(unsafeNumber)) {
    return `${step.operation} · ${exactValue}`;
  }
  const words = plainStep(plain, step);
  if (!words) {
    const operation = entity
      ? step.operation
      : `Unknown entity · ${step.operation}`;
    return step.parameters_expr === undefined
      ? operation
      : `${operation} · Parameters from ${step.parameters_expr}`;
  }
  const [verb, target, suffix] = words.phrase;
  if (
    typeof verb !== "string" ||
    typeof target !== "object" ||
    !("entity" in target)
  ) {
    return step.operation;
  }
  const action =
    entity?.type === "hearth.brightness/v1"
      ? "Set brightness"
      : (cardVerbs[step.operation] ?? verb.trim());
  return `${action}${typeof suffix === "string" ? suffix : ""}`.replaceAll(
    "\u00A0",
    " "
  );
};

const reading = (entity: Entity | undefined, pointer: string) => {
  if (!pointer) {
    return "Whole state";
  }
  if (
    !entity ||
    !stateField({
      entity_id: entity.id,
      entity_type: entity.type,
      field: pointer,
    })
  ) {
    return pointer;
  }
  const field = pointer.slice(1).replaceAll("_", " ").replaceAll("/", " ");
  return `${field.charAt(0).toUpperCase()}${field.slice(1)} · ${pointer}`;
};

const sentence = (summary: FlowSummary) =>
  [summary.subject, summary.detail].filter(Boolean).join(" ");

export const flowSummaries = (facts: FlowFacts, plain: PlainFacts) => {
  const entity = (id: string) =>
    reference(
      facts.entities,
      id,
      (item) =>
        facts.devices.find((device) => device.id === item.device_id)?.name
    );

  const text = (phrase: Phrase) =>
    phraseText(
      phrase,
      (id) => entity(id).subject,
      (id) => reference(facts.automations, id).subject
    );

  const triggerCard = (trigger: AutomationTrigger): FlowSummary => {
    const phrase = plainTrigger(
      plain,
      trigger.kind === "observation" ? transition(trigger) : trigger
    );
    if (trigger.kind === "cron") {
      const schedule = phrase?.[0];
      return typeof schedule === "string"
        ? { subject: schedule.charAt(0).toUpperCase() + schedule.slice(1) }
        : { subject: trigger.expression, code: true };
    }
    const who = entity(trigger.entity_id);
    if (phrase) {
      return { ...who, detail: text(phrase.slice(1)).trim() };
    }
    if (trigger.kind === "entity_event") {
      return { ...who, detail: trigger.event_name };
    }
    const found = plain.entity(trigger.entity_id);
    if (trigger.kind === "observation") {
      return { ...who, detail: exactObservation(found, trigger) };
    }
    return {
      ...who,
      detail: `${criteria(found, trigger.comparisons)} for ${automationDurationText(trigger.for_seconds * 1000)}`,
    };
  };

  // Resolve exact leaves in place, including inside grouped conditions.
  const resolve = (part: PlainPart): Phrase => {
    if (typeof part === "string") {
      return [part];
    }
    if ("exactTrigger" in part) {
      return [sentence(triggerCard(part.exactTrigger))];
    }
    if ("exactCondition" in part) {
      const condition = part.exactCondition;
      if (condition.kind === "entity_state") {
        const age = condition.max_age_seconds;
        const limit =
          age === undefined
            ? ""
            : ` (reading at most ${automationDurationText(age * 1000)} old)`;
        const field = criteria(plain.entity(condition.entity_id), [condition]);
        return [{ entity: condition.entity_id }, ` ${field}${limit}`];
      }
      if (condition.kind === "trigger") {
        return [`started by ${condition.trigger_ids.join(" or ")}`];
      }
    }
    return [part];
  };

  const conditionCard = (
    condition: AutomationBranchCondition,
    path: JsonPath,
    triggers: readonly AutomationTrigger[]
  ): FlowSummary => {
    const phrase = plainCondition(plain, condition, path, triggers).flatMap(
      resolve
    );
    const [first, ...rest] = phrase;
    if (typeof first === "object" && "expression" in first && !rest.length) {
      return { subject: first.expression, code: true };
    }
    if (
      typeof first === "object" &&
      "entity" in first &&
      (condition.kind === "entity_state" || condition.kind === "not")
    ) {
      return { ...entity(first.entity), detail: text(rest).trim() };
    }
    return { subject: text(phrase) };
  };

  const stepCard = (step: AutomationStep): FlowSummary => {
    switch (step.kind) {
      case "command": {
        return {
          ...entity(step.entity_id),
          detail: commandAction(plain, step),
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
          ...reference(facts.automations, step.automation_id),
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
          detail: reading(plain.entity(step.entity_id), step.value_pointer),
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
  return { triggerCard, conditionCard, stepCard };
};
