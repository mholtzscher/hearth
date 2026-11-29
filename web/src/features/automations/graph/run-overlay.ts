import type {
  AutomationAdmissionCause,
  AutomationConditionNodeResult,
  AutomationHistoryEntry,
  AutomationRun,
  AutomationSkip,
  AutomationSkipReason,
  AutomationStepExecution,
} from "../../../api/types";
import { assertNever } from "../definition-tree";
import { graphAdmissionId, graphStartId } from "./graph-model";
import type {
  AutomationGraph,
  GraphFork,
  GraphItem,
  GraphSequence,
  GraphSide,
} from "./graph-model";

/**
 * What one retained history entry establishes about each part of its graph.
 * Only recorded evidence counts: a Run's trace holds a row for every durably
 * reached Step and none for unreached or unselected ones, a branch row records
 * its selection before any child runs, and a Skip records why no Run started.
 */

/** A node's part in the Run, from its execution phase or its absence. */
export type RunNodeState =
  | "done"
  | "failed"
  | "running"
  | "interrupted"
  /** A Skip ended here: the start (busy, stale Fact) or the admission check. */
  | "skipped"
  /** The entry is over and recorded no reach of this node. */
  | "not-reached"
  /** The Run is still going and has not reached this node yet. */
  | "upcoming";

/** Whether the path went along a connector: `unknown` while a Run can still go either way. */
export type RunPath = "taken" | "not-taken" | "unknown";

export type AdmissionOutcome =
  | "passed"
  | "not-passed"
  | "unknown"
  | "bypassed"
  | "not-configured"
  | "not-evaluated";

export interface RunNode {
  state: RunNodeState;
  /** The Step's execution row, when it was reached. */
  execution?: AutomationStepExecution;
}

export interface RunOverlay {
  entry: AutomationHistoryEntry;
  /** Keyed by graph node id: Step ids, `#start`, `#admission`, `#skip` and `#end`. */
  nodes: ReadonlyMap<string, RunNode>;
  /** The connector into each sequence item, keyed by the item's id. */
  into: ReadonlyMap<string, RunPath>;
  /** Each fork side, keyed by side id. */
  sides: ReadonlyMap<string, RunPath>;
  /**
   * Whether the path left each fork side for the line below its fork, keyed by
   * side id. A Run that failed or stopped inside a side took it without leaving.
   */
  exits: ReadonlyMap<string, RunPath>;
  admission: AdmissionOutcome;
  /** Admission Condition results by Condition id, where they were evaluated. */
  admissionResults: ReadonlyMap<string, AutomationConditionNodeResult>;
  cause: AutomationAdmissionCause;
  /** The Trigger ids that started a Run, or that matched for a Skip. */
  matchedTriggerIds: readonly string[];
  skipReason?: AutomationSkipReason;
  /** The node where a failed or interrupted Run stopped, when a Step recorded it. */
  stoppedAt?: string;
  /** The Step a running Run is in, when one is running. */
  runningAt?: string;
}

const stepState = (execution: AutomationStepExecution): RunNodeState => {
  switch (execution.phase) {
    case "succeeded": {
      return "done";
    }
    case "failed": {
      return "failed";
    }
    case "running": {
      return "running";
    }
    case "interrupted": {
      return "interrupted";
    }
    default: {
      return assertNever(execution);
    }
  }
};

/** The side a branch row selected, or undefined when it selected none (unknown or error). */
const selectedSide = (
  fork: GraphFork,
  execution: AutomationStepExecution
): GraphSide | undefined => {
  const side = (kind: GraphSide["kind"], branchId?: string) =>
    fork.sides.find((candidate) =>
      branchId === undefined
        ? candidate.kind === kind
        : candidate.id === `${fork.id}/branch/${branchId}`
    );
  if (execution.kind === "if") {
    switch (execution.evidence.outcome) {
      case "then": {
        return side("then");
      }
      // With no else, a false Condition selects the empty else side.
      case "else":
      case "no_match": {
        return side("else");
      }
      default: {
        return undefined;
      }
    }
  }
  if (execution.kind === "choose") {
    const { evidence } = execution;
    switch (evidence.outcome) {
      case "branch": {
        return side("branch", evidence.selected_branch_id);
      }
      // With no default, no match selects the empty default side.
      case "default":
      case "no_match": {
        return side("default");
      }
      default: {
        return undefined;
      }
    }
  }
  return undefined;
};

const admissionOf = (entry: AutomationHistoryEntry): AdmissionOutcome => {
  const decision =
    entry.kind === "run"
      ? entry.run.condition_decision
      : entry.skip.condition_decision;
  switch (decision.mode) {
    case "not_configured": {
      return "not-configured";
    }
    case "not_evaluated": {
      return "not-evaluated";
    }
    case "bypassed": {
      return "bypassed";
    }
    case "evaluated": {
      if (decision.evaluation.result === "true") {
        return "passed";
      }
      return decision.evaluation.result === "false" ? "not-passed" : "unknown";
    }
    default: {
      return assertNever(decision);
    }
  }
};

/** What the entry establishes before walking the graph. */
interface EntryFacts {
  run?: AutomationRun;
  skip?: AutomationSkip;
  executions: ReadonlyMap<string, AutomationStepExecution>;
  /** A finished Run or any Skip: nothing more will be reached. */
  terminal: boolean;
  /** A Run started, so it passed (or skipped) the admission check. */
  startedRun: boolean;
  /** The admission check decided this entry: a Run, or a Condition Skip. */
  reachedAdmission: boolean;
}

const entryFacts = (entry: AutomationHistoryEntry): EntryFacts => {
  const run = entry.kind === "run" ? entry.run : undefined;
  const skip = entry.kind === "skip" ? entry.skip : undefined;
  return {
    ...(run ? { run } : {}),
    ...(skip ? { skip } : {}),
    executions: new Map(
      (run?.executions ?? []).map((execution) => [execution.step_id, execution])
    ),
    terminal: run?.status !== "running",
    startedRun: run !== undefined,
    reachedAdmission:
      run !== undefined ||
      skip?.reason === "conditions_false" ||
      skip?.reason === "conditions_unknown",
  };
};

const admissionState = (facts: EntryFacts): RunNodeState => {
  if (facts.startedRun) {
    return "done";
  }
  return facts.reachedAdmission ? "skipped" : "not-reached";
};

/** Walks the graph and records each node's state and each connector's path. */
const drawPaths = (graph: AutomationGraph, facts: EntryFacts) => {
  const nodes = new Map<string, RunNode>();
  const into = new Map<string, RunPath>();
  const sides = new Map<string, RunPath>();
  const exits = new Map<string, RunPath>();
  /** Whether the Run went through every item of a sequence it entered. */
  const completes = (sequence: GraphSequence): boolean =>
    sequence.every((item) => {
      if (item.type !== "fork") {
        return item.type === "step"
          ? facts.executions.get(item.id)?.phase === "succeeded"
          : true;
      }
      if (item.check.type === "admission") {
        return facts.startedRun;
      }
      const execution = facts.executions.get(item.id);
      const selected =
        execution?.phase === "succeeded"
          ? selectedSide(item, execution)
          : undefined;
      return selected ? completes(selected.sequence) : false;
    });
  const exit = (side: GraphFork["sides"][number], path: RunPath): RunPath => {
    if (path !== "taken" || completes(side.sequence)) {
      return path;
    }
    return facts.terminal ? "not-taken" : "unknown";
  };
  /** A path that is not taken is "unknown" while a Run could still take it. */
  const absent = (onPath: boolean): RunPath =>
    onPath && !facts.terminal ? "unknown" : "not-taken";
  const unreached = (onPath: boolean): RunNodeState =>
    onPath && !facts.terminal ? "upcoming" : "not-reached";
  const reached = (id: string, onPath: boolean) => {
    const execution = facts.executions.get(id);
    nodes.set(
      id,
      execution
        ? { state: stepState(execution), execution }
        : { state: unreached(onPath) }
    );
    into.set(id, execution ? "taken" : absent(onPath));
    return execution;
  };

  const visitAdmission = (fork: GraphFork) => {
    nodes.set(fork.id, { state: admissionState(facts) });
    into.set(fork.id, facts.reachedAdmission ? "taken" : "not-taken");
    for (const side of fork.sides) {
      const taken =
        side.kind === "pass"
          ? facts.startedRun
          : facts.reachedAdmission && !facts.startedRun;
      sides.set(side.id, taken ? "taken" : "not-taken");
      exits.set(side.id, taken ? "taken" : "not-taken");
      walk(side.sequence, taken);
    }
  };
  const visitFork = (fork: GraphFork, onPath: boolean) => {
    if (fork.check.type === "admission") {
      visitAdmission(fork);
      return;
    }
    const execution = reached(fork.id, onPath);
    const selected = execution ? selectedSide(fork, execution) : undefined;
    for (const side of fork.sides) {
      let path = absent(onPath);
      if (execution) {
        path = side === selected ? "taken" : "not-taken";
      }
      sides.set(side.id, path);
      exits.set(side.id, exit(side, path));
      walk(side.sequence, path !== "not-taken");
    }
  };
  const visit = (item: GraphItem, onPath: boolean) => {
    switch (item.type) {
      case "fork": {
        visitFork(item, onPath);
        return;
      }
      case "start": {
        const late =
          facts.skip?.reason === "automation_busy" ||
          facts.skip?.reason === "stale_fact";
        nodes.set(item.id, { state: late ? "skipped" : "done" });
        into.set(item.id, "taken");
        return;
      }
      case "end": {
        const done = facts.run?.status === "succeeded";
        nodes.set(item.id, { state: done ? "done" : unreached(onPath) });
        into.set(item.id, done ? "taken" : absent(onPath));
        return;
      }
      case "stop": {
        const skipped = facts.reachedAdmission && !facts.startedRun;
        nodes.set(item.id, { state: skipped ? "skipped" : "not-reached" });
        into.set(item.id, skipped ? "taken" : "not-taken");
        return;
      }
      case "step": {
        reached(item.id, onPath);
        return;
      }
      default: {
        assertNever(item);
      }
    }
  };
  const walk = (sequence: GraphSequence, onPath: boolean) => {
    for (const item of sequence) {
      visit(item, onPath);
    }
  };
  walk(graph.sequence, true);
  return { nodes, into, sides, exits };
};

/** Where the entry stopped and where a running Run is. */
const stopPoints = (facts: EntryFacts) => {
  const ordered = [...facts.executions.values()].toSorted(
    (a, b) => a.sequence - b.sequence
  );
  const stopped = ordered.findLast(
    (execution) =>
      execution.phase === "failed" || execution.phase === "interrupted"
  );
  const running = ordered.find((execution) => execution.phase === "running");
  let stoppedAt = stopped?.step_id;
  if (facts.skip) {
    stoppedAt = facts.reachedAdmission ? graphAdmissionId : graphStartId;
  }
  return {
    ...(stoppedAt ? { stoppedAt } : {}),
    ...(running ? { runningAt: running.step_id } : {}),
  };
};

/** Draw a history entry on a graph built from the same definition (a Run's snapshot). */
export const describeRunOnGraph = (
  graph: AutomationGraph,
  entry: AutomationHistoryEntry
): RunOverlay => {
  const facts = entryFacts(entry);
  const decision =
    entry.kind === "run"
      ? entry.run.condition_decision
      : entry.skip.condition_decision;
  return {
    entry,
    ...drawPaths(graph, facts),
    admission: admissionOf(entry),
    admissionResults: new Map(
      decision.mode === "evaluated"
        ? decision.evaluation.nodes.map((node) => [node.id, node])
        : []
    ),
    cause: entry.kind === "run" ? entry.run.cause : entry.skip.cause,
    matchedTriggerIds:
      entry.kind === "run"
        ? entry.run.matched_trigger_ids
        : entry.skip.matched_triggers.map((trigger) => trigger.id),
    ...(entry.kind === "skip" ? { skipReason: entry.skip.reason } : {}),
    ...stopPoints(facts),
  };
};

/** Every Step in a graph, in reading order, for counting and naming. */
export const graphSteps = (graph: AutomationGraph): string[] => {
  const ids: string[] = [];
  const walk = (sequence: GraphSequence) => {
    for (const item of sequence) {
      if (item.type === "fork") {
        if (item.check.type !== "admission") {
          ids.push(item.id);
        }
        for (const side of item.sides) {
          walk(side.sequence);
        }
      } else if (item.type === "step") {
        ids.push(item.id);
      }
    }
  };
  walk(graph.sequence);
  return ids;
};
