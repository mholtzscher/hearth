import type { JsonPath } from "../../../api/automation-json";
import type {
  AutomationBranchCondition,
  AutomationDefinition,
  AutomationStep,
  AutomationTrigger,
} from "../../../api/types";
import type {
  AutomationGraph,
  GraphFork,
  GraphItem,
  GraphLinearStep,
  GraphSequence,
  GraphSide,
} from "../graph/graph-model";
import {
  describeAutomationGraph,
  graphEndId,
  graphSkipId,
  graphStartId,
} from "../graph/graph-model";

/**
 * Where a new Step goes when the person presses the edge's `+`: index `index`
 * of the Step sequence at `path`. `create` marks an absent Else or Default,
 * whose array the insert creates.
 */
export interface InsertPoint {
  path: JsonPath;
  index: number;
  create?: boolean;
}

/** What one canvas box stands for, with the definition path its edits target. */
export type FlowNodeData =
  | {
      kind: "start";
      definition: AutomationDefinition;
      trigger?: AutomationTrigger;
    }
  | {
      kind: "admission";
      path: JsonPath;
      condition: NonNullable<AutomationDefinition["conditions"]>;
    }
  | { kind: "step"; path: JsonPath; step: GraphLinearStep }
  | {
      kind: "check";
      path: JsonPath;
      step: Extract<AutomationStep, { kind: "if" | "choose" }>;
    }
  | { kind: "join" }
  /**
   * A greyed card standing for an empty side: nothing happens there and the
   * Automation carries on. Pressing it adds the side's first Step at `insert`.
   */
  | { kind: "noop"; insert: InsertPoint; side: GraphSide["kind"] }
  | { kind: "stop" }
  | { kind: "end" }
  /** A Skip from an older revision keeps no Steps; End says so. */
  | { kind: "omitted" };

/**
 * The Run-model connector a flow edge stands for (`run-overlay.ts`): the line
 * into an item, a check's side, or a side's way back to the line below.
 */
export type FlowEdgeRun =
  | { into: string }
  | { side: string }
  | { exit: string };

export interface FlowNodeModel {
  id: string;
  data: FlowNodeData;
}

export interface FlowEdgeModel {
  id: string;
  source: string;
  target: string;
  label?: string;
  branch?: { condition: AutomationBranchCondition; path: JsonPath };
  /** Absent where a Step cannot go, such as the admission check's No side. */
  insert?: InsertPoint;
  /** The Run-model connector this edge draws. */
  run: FlowEdgeRun;
  /** Which end of the line carries the `+`: next to a join, many lines meet. */
  plusAt?: "source" | "target";
  /** No `+` button: the target offers it; the line still takes drops. */
  quietPlus?: boolean;
  sourceHandle?: string;
  targetHandle?: string;
}

/**
 * The plan's shape for layout: Automations are series-parallel, so a tree of
 * sequences and forks places every node without a general graph layout.
 */
export type FlowBlock =
  | { type: "node"; id: string }
  | { type: "sequence"; items: FlowBlock[] }
  | { type: "fan-in"; sides: FlowBlock[]; join: string }
  | { type: "fork"; check: string; sides: FlowBlock[]; join: string }
  /** A node with a short dead end beside it: the Only if and its No. */
  | { type: "aside"; node: string; aside: string };

export interface FlowModel {
  definition: AutomationDefinition;
  graph: AutomationGraph;
  nodes: FlowNodeModel[];
  edges: FlowEdgeModel[];
  root: FlowBlock;
}

const sidePath = (fork: GraphFork, side: GraphSide): JsonPath => {
  const { path } = fork.check;
  switch (side.kind) {
    case "then":
    case "else":
    case "default": {
      return [...path, side.kind];
    }
    case "branch": {
      return [...path, "branches", side.index, "steps"];
    }
    default: {
      return path;
    }
  }
};

const sideCaption = (side: GraphSide) => {
  switch (side.kind) {
    case "then":
    case "pass": {
      return { label: "Yes" };
    }
    case "else":
    case "skip": {
      return { label: "No" };
    }
    case "default": {
      return { label: "Otherwise" };
    }
    case "branch": {
      return { branch: { condition: side.condition, path: side.path } };
    }
    default: {
      return {};
    }
  }
};

export const startNodeId = (triggerId: string, triggerCount: number) =>
  triggerCount > 1 ? `${graphStartId}/trigger/${triggerId}` : graphStartId;

/**
 * Flatten the existing graph model into canvas nodes and edges. Every fork
 * that rejoins gets a small join node, so each sequence has exactly one way in
 * and one way out and every edge maps to one insertion point.
 */
export const describeFlow = (
  definition: AutomationDefinition,
  { stepsOmitted = false }: { stepsOmitted?: boolean } = {}
): FlowModel => {
  const nodes: FlowNodeModel[] = [];
  const edges: FlowEdgeModel[] = [];
  const kinds = new Map<string, FlowNodeData["kind"]>();
  const add = (id: string, data: FlowNodeData) => {
    nodes.push({ id, data });
    kinds.set(id, data.kind);
    return { type: "node", id } as const;
  };
  const edge = (
    source: string,
    target: string,
    extra: Omit<FlowEdgeModel, "id" | "source" | "target">
  ) => {
    edges.push({
      id: `${source}->${target}`,
      source,
      target,
      plusAt: kinds.get(target) === "join" ? "source" : "target",
      ...extra,
    });
  };

  /** One incoming connection still waiting for its target. */
  interface Pending extends Pick<FlowEdgeModel, "label" | "branch"> {
    source: string;
    /** The connector this line carries; by default, the line into its target. */
    run?: FlowEdgeRun;
  }

  const connect = (
    { source, run, ...caption }: Pending,
    target: string,
    insert?: InsertPoint
  ) =>
    edge(source, target, { insert, run: run ?? { into: target }, ...caption });

  const fork = (
    item: GraphFork,
    incoming: Pending,
    insert: InsertPoint
  ): { block: FlowBlock; out: Pending } => {
    const { check } = item;
    if (check.type === "admission") {
      add(item.id, {
        kind: "admission",
        path: check.path,
        condition: check.condition,
      });
      connect(incoming, item.id);
      const stop = graphSkipId;
      add(stop, { kind: "stop" });
      edge(item.id, stop, {
        run: { side: `${item.id}/skip` },
        label: "No",
        sourceHandle: "right",
        targetHandle: "left",
      });
      return {
        block: { type: "aside", node: item.id, aside: stop },
        out: { source: item.id, label: "Yes" },
      };
    }
    add(item.id, { kind: "check", path: check.path, step: check.step });
    connect(incoming, item.id, insert);
    const join = `${item.id}/join`;
    const sides: FlowBlock[] = [];
    const exits: { pending: Pending; insert?: InsertPoint }[] = [];
    for (const side of item.sides) {
      const path = sidePath(item, side);
      const caption = sideCaption(side);
      const into = {
        source: item.id,
        ...caption,
        run: { side: side.id },
      };
      if (side.sequence.length === 0) {
        const noop = `${side.id}/noop`;
        const first = { path, index: 0, create: true };
        sides.push(add(noop, { kind: "noop", insert: first, side: side.kind }));
        // The card is its own `+`; the line keeps the insert only as a drop target.
        edge(into.source, noop, {
          ...caption,
          run: into.run,
          insert: first,
          quietPlus: true,
        });
        exits.push({ pending: { source: noop, run: { exit: side.id } } });
        continue;
      }
      const result = sequence(side.sequence, path, into);
      sides.push(result.block);
      exits.push({
        pending: { ...result.out, run: { exit: side.id } },
        insert: { path, index: side.sequence.length },
      });
    }
    add(join, { kind: "join" });
    for (const exit of exits) {
      connect(exit.pending, join, exit.insert);
    }
    return {
      block: { type: "fork", check: item.id, sides, join },
      out: { source: join },
    };
  };

  const sequence = (
    items: GraphSequence,
    path: JsonPath,
    incoming: Pending
  ): { block: FlowBlock; out: Pending } => {
    let pending = incoming;
    const blocks: FlowBlock[] = [];
    for (const [index, item] of items.entries()) {
      const insert = { path, index };
      if (item.type === "fork") {
        const result = fork(item, pending, insert);
        blocks.push(result.block);
        pending = result.out;
        continue;
      }
      if (item.type !== "step") {
        continue;
      }
      blocks.push(
        add(item.id, {
          kind: "step",
          path: item.path,
          step: item.step,
        })
      );
      connect(pending, item.id, insert);
      pending = { source: item.id };
    }
    return { block: { type: "sequence", items: blocks }, out: pending };
  };

  const graph = describeAutomationGraph(definition);
  const root: FlowBlock[] = [];
  const { triggers } = definition;
  let pending: Pending;
  if (triggers.length > 1) {
    const join = `${graphStartId}/join`;
    // The graph has one Start followed by admission, the first Step or End.
    // Each incoming line shares that connector; its source identifies the Trigger.
    const run = { into: graph.sequence[1].id };
    const sides = triggers.map((trigger) => {
      const id = startNodeId(trigger.id, triggers.length);
      return add(id, { kind: "start", definition, trigger });
    });
    add(join, { kind: "join" });
    for (const side of sides) {
      edge(side.id, join, { run });
    }
    root.push({ type: "fan-in", sides, join });
    pending = { source: join };
  } else {
    root.push(
      add(graphStartId, {
        kind: "start",
        definition,
        ...(triggers.length ? { trigger: triggers[0] } : {}),
      })
    );
    pending = { source: graphStartId };
  }
  const steps: GraphItem[] = [];
  for (const item of graph.sequence) {
    if (item.type === "fork" && item.check.type === "admission") {
      const result = fork(item, pending, { path: ["steps"], index: 0 });
      root.push(result.block);
      pending = result.out;
    } else if (item.type === "step" || item.type === "fork") {
      steps.push(item);
    }
  }
  const body = sequence(steps, ["steps"], pending);
  root.push(
    body.block,
    add(graphEndId, { kind: stepsOmitted ? "omitted" : "end" })
  );
  connect(body.out, graphEndId, {
    path: ["steps"],
    index: definition.steps.length,
  });
  return {
    definition,
    graph,
    nodes,
    edges,
    root: { type: "sequence", items: root },
  };
};

export const focusTarget = (data?: FlowNodeData) => {
  switch (data?.kind) {
    case "start": {
      return data.trigger ? `trigger:${data.trigger.id}` : "automation";
    }
    case "admission": {
      return "automation";
    }
    case "check":
    case "step": {
      return `step:${data.step.id}`;
    }
    default: {
      break;
    }
  }
};
