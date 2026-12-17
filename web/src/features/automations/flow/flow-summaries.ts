import { automationJsonFieldSource } from "../../../api/automation-json";
import type { JsonPath } from "../../../api/automation-json";
import type {
  AutomationBranchCondition,
  AutomationStep,
  AutomationTrigger,
} from "../../../api/types";
import { automationDurationText } from "../definition-tree";
import type { GraphLinearStep } from "../graph/graph-model";
import { phraseText } from "../plain-run-wording";
import {
  describeCommand,
  describeCondition,
  describeTrigger,
  exactValue,
  plainStep,
  readingLabel,
  sentence,
  unsafeNumber,
} from "../plain-wording";
import type { Description, Phrase, PlainFacts } from "../plain-wording";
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

/** Plain household wording from the read view, with a terse exact fallback. */
export const flowSummaries = (
  facts: FlowFacts,
  references: "exact" | "names" = "exact"
) => {
  const namesOnly = references === "names";
  const plain: PlainFacts = {
    entity: (id) => facts.entities.find((item) => item.id === id),
    destinationName: (id) => {
      const destination = reference(facts.destinations, id);
      return destination.code ? undefined : destination.subject;
    },
  };
  const entity = (id: string) =>
    reference(
      facts.entities,
      id,
      namesOnly ? "Device" : undefined,
      (item) =>
        facts.devices.find((device) => device.id === item.device_id)?.name
    );

  const text = (phrase: Phrase) =>
    phraseText(
      phrase,
      (id) => entity(id).subject,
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

  const triggerCard = (trigger: AutomationTrigger): FlowSummary => {
    const description = describeTrigger(plain, trigger, "inline");
    if (!description) {
      return { subject: namesOnly ? "Trigger" : trigger.id, code: true };
    }
    const summary = card(description);
    if (trigger.kind !== "cron" || summary.code) {
      return summary;
    }
    const { subject } = summary;
    return { subject: subject.charAt(0).toUpperCase() + subject.slice(1) };
  };

  const conditionCard = (
    condition: AutomationBranchCondition,
    path: JsonPath,
    triggers: readonly AutomationTrigger[]
  ): FlowSummary => {
    const description = describeCondition(
      plain,
      condition,
      path,
      triggers,
      namesOnly ? "names" : "inline"
    );
    const summary = card(description);
    if (summary.code) {
      return summary;
    }
    return {
      ...summary,
      parts: sentence(description).map((part) => ({
        part,
        text: text([part]),
      })),
    };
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
