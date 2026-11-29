import type { JsonPath } from "../../../api/automation-json";
import type {
  AutomationBranchCondition,
  AutomationChooseStep,
  AutomationCondition,
  AutomationDefinition,
  AutomationIfStep,
  AutomationStep,
  AutomationTrigger,
} from "../../../api/types";
import { assertNever } from "../definition-tree";

/**
 * The plan of one Automation as a tree of nodes and forks, in execution order.
 * It carries definition values and their JSON paths, not words: the graph
 * renders them with the read view's own Trigger, Condition and Step wording.
 *
 * Ids are stable and unique. A Step node and a branching Step's check take the
 * Step id. Synthetic nodes start with `#`, and side ids add `/` segments; Core's
 * id pattern (`[a-z0-9][a-z0-9_-]*`) allows neither, so they never collide.
 */
export interface AutomationGraph {
  sequence: GraphSequence;
}

export type GraphSequence = readonly GraphItem[];
export type GraphItem = GraphNode | GraphFork;

/** Steps that occupy one box; branching Steps become forks. */
export type GraphLinearStep = Exclude<
  AutomationStep,
  AutomationIfStep | AutomationChooseStep
>;

export type GraphNode =
  | {
      type: "start";
      id: "#start";
      triggers: readonly { trigger: AutomationTrigger; path: JsonPath }[];
    }
  | { type: "step"; id: string; step: GraphLinearStep; path: JsonPath }
  | { type: "stop"; id: string }
  | { type: "end"; id: "#end" };

/** What a fork decides on: the admission Conditions or a branching Step. */
export type GraphCheck =
  | { type: "admission"; condition: AutomationCondition; path: JsonPath }
  | { type: "if"; step: AutomationIfStep; path: JsonPath }
  | { type: "choose"; step: AutomationChooseStep; path: JsonPath };

export interface GraphFork {
  type: "fork";
  id: string;
  check: GraphCheck;
  /** Two or more sides in definition order. */
  sides: readonly GraphSide[];
}

/**
 * One way out of a check. `pass` and `skip` belong to the admission check; a
 * `skip` side ends the Automation, and every other side rejoins after the fork.
 * An absent `else` or `default` is an empty side: execution carries on.
 */
export type GraphSide = {
  id: string;
  sequence: GraphSequence;
} & (
  | { kind: "then" | "else" | "default" | "pass" | "skip" }
  | {
      kind: "branch";
      /** Position among the Choose branches, from zero. */
      index: number;
      condition: AutomationBranchCondition;
      path: JsonPath;
    }
);

export const graphStartId = "#start";
export const graphEndId = "#end";
export const graphAdmissionId = "#admission";
export const graphSkipId = "#skip";

/** Whether execution continues after the fork from this side. */
export const sideRejoins = (side: GraphSide) => side.kind !== "skip";

const sequence = (steps: AutomationStep[], path: JsonPath): GraphSequence =>
  steps.map((step, index) => item(step, [...path, index]));

const item = (step: AutomationStep, path: JsonPath): GraphItem => {
  switch (step.kind) {
    case "if": {
      return {
        type: "fork",
        id: step.id,
        check: { type: "if", step, path },
        sides: [
          {
            id: `${step.id}/then`,
            kind: "then",
            sequence: sequence(step.then, [...path, "then"]),
          },
          {
            id: `${step.id}/else`,
            kind: "else",
            sequence: sequence(step.else ?? [], [...path, "else"]),
          },
        ],
      };
    }
    case "choose": {
      return {
        type: "fork",
        id: step.id,
        check: { type: "choose", step, path },
        sides: [
          ...step.branches.map((branch, index): GraphSide => ({
            id: `${step.id}/branch/${branch.id}`,
            kind: "branch",
            index,
            condition: branch.conditions,
            path: [...path, "branches", index, "conditions"],
            sequence: sequence(branch.steps, [
              ...path,
              "branches",
              index,
              "steps",
            ]),
          })),
          {
            id: `${step.id}/default`,
            kind: "default",
            sequence: sequence(step.default ?? [], [...path, "default"]),
          },
        ],
      };
    }
    case "command":
    case "delay":
    case "notification":
    case "function":
    case "sub_automation":
    case "set_variables":
    case "read_state": {
      return { type: "step", id: step.id, step, path };
    }
    default: {
      return assertNever(step);
    }
  }
};

/**
 * Lay out a definition that `readAutomationDocument` accepted; its depth and
 * node bounds keep this traversal bounded.
 */
export const describeAutomationGraph = (
  definition: AutomationDefinition
): AutomationGraph => {
  const start: GraphNode = {
    type: "start",
    id: graphStartId,
    triggers: definition.triggers.map((trigger, index) => ({
      trigger,
      path: ["triggers", index],
    })),
  };
  const admission: GraphItem[] = definition.conditions
    ? [
        {
          type: "fork",
          id: graphAdmissionId,
          check: {
            type: "admission",
            condition: definition.conditions,
            path: ["conditions"],
          },
          sides: [
            { id: `${graphAdmissionId}/pass`, kind: "pass", sequence: [] },
            {
              id: `${graphAdmissionId}/skip`,
              kind: "skip",
              sequence: [{ type: "stop", id: graphSkipId }],
            },
          ],
        },
      ]
    : [];
  return {
    sequence: [
      start,
      ...admission,
      ...sequence(definition.steps, ["steps"]),
      { type: "end", id: graphEndId },
    ],
  };
};
