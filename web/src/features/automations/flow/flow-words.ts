import { createContext, useContext } from "react";

import type { JsonPath } from "../../../api/automation-json";
import type {
  AutomationBranchCondition,
  AutomationStep,
  AutomationTrigger,
  Device,
  Entity,
} from "../../../api/types";
import { automationDurationText } from "../definition-tree";
import { phraseText } from "../plain-run-wording";
import { plainCondition, plainStep, plainTrigger } from "../plain-wording";
import type { Phrase, PlainFacts } from "../plain-wording";
import { flowSummaries } from "./flow-summaries";

export type { FlowSummary } from "./flow-summaries";

/** What the canvas knows beyond the definition: names for ids. */
export interface FlowFacts {
  entities: readonly Entity[];
  devices: readonly Device[];
  destinations: readonly { id: string; name: string }[];
  automations: readonly { id: string; name: string }[];
  /** Whether the Automations list arrived, so an absent child is missing. */
  automationsLoaded: boolean;
}

export interface FlowWords extends ReturnType<typeof flowSummaries> {
  facts: FlowFacts;
  step: (step: AutomationStep) => string;
  trigger: (trigger: AutomationTrigger) => string;
  condition: (
    condition: AutomationBranchCondition,
    path: JsonPath,
    triggers: readonly AutomationTrigger[]
  ) => string;
}

/** Plain household wording from the read view, with a terse exact fallback. */
export const flowWords = (facts: FlowFacts): FlowWords => {
  const plain: PlainFacts = {
    entity: (id) => facts.entities.find((entity) => entity.id === id),
    destinationName: (id) =>
      facts.destinations.find((destination) => destination.id === id)?.name,
  };
  const entityName = (id: string) => plain.entity(id)?.name;
  const automationName = (id: string) =>
    facts.automations.find((automation) => automation.id === id)?.name;
  const text = (phrase: Phrase) =>
    phraseText(phrase, entityName, automationName);
  const exactStep = (step: AutomationStep): string => {
    switch (step.kind) {
      case "command": {
        return `${step.operation} ${entityName(step.entity_id) ?? step.entity_id}`;
      }
      case "delay": {
        return `Wait ${automationDurationText(step.duration_ms)}`;
      }
      case "notification": {
        return `Notify: ${step.message ?? step.message_expr ?? ""}`;
      }
      case "function": {
        return `Call ${step.function_key}`;
      }
      case "sub_automation": {
        return `Run ${automationName(step.automation_id) ?? step.automation_id}`;
      }
      case "set_variables": {
        return `Set ${Object.keys({ ...step.assignments, ...step.assignments_expr }).join(", ")}`;
      }
      case "read_state": {
        return `Read ${entityName(step.entity_id) ?? step.entity_id}`;
      }
      case "if": {
        return "If";
      }
      case "choose": {
        return "Choose";
      }
      default: {
        return "Step";
      }
    }
  };
  return {
    facts,
    ...flowSummaries(facts, plain),
    step: (step) => {
      const wording = plainStep(plain, step);
      return wording ? text(wording.phrase) : exactStep(step);
    },
    trigger: (trigger) => {
      const phrase = plainTrigger(plain, trigger);
      return phrase ? text(phrase) : `${trigger.kind} ${trigger.id}`;
    },
    condition: (condition, path, triggers) =>
      text(plainCondition(plain, condition, path, triggers)),
  };
};

export const FlowWordsContext = createContext<FlowWords | null>(null);

export const useFlowWords = () => {
  const words = useContext(FlowWordsContext);
  if (!words) {
    throw new Error("FlowWordsContext is missing");
  }
  return words;
};
