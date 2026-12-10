import type {
  AutomationBranchCondition,
  AutomationDefinition,
  AutomationHistoryEntry,
} from "../../../api/types";
import type { ReadReferences } from "../automation-read";
import { stepKindText } from "../automation-read";
import {
  describeAutomationGraph,
  graphAdmissionId,
  graphEndId,
  graphSkipId,
  graphStartId,
} from "../graph/graph-model";
import type { RunDetailsTimes } from "../graph/run-details";
import { describeRunOnGraph, graphSteps } from "../graph/run-overlay";
import type { RunNodeState, RunOverlay, RunPath } from "../graph/run-overlay";
import {
  admissionWords,
  causeWords,
  executionWords,
  phraseText,
  runSummary,
  startSkipWords,
} from "../plain-run-wording";
import type { RunWords } from "../plain-run-wording";
import { plainCondition, plainStep } from "../plain-wording";
import type { PlainFacts } from "../plain-wording";
import {
  admissionCardLine,
  executionCardLine,
  outcomeName,
  startCardLine,
} from "../run-card-lines";
import type { CardLine } from "../run-card-lines";
import { snapshotStep } from "../run-evidence";
import type { FlowModel } from "./flow-model";

/** What a drawn Run adds to one card. */
export interface FlowRunNode {
  state: RunNodeState;
  /** At most one line, only when the Run did something the plan doesn't say. */
  line?: { tone: CardLine["tone"]; text: string; pending: boolean };
  /** Spoken after the card's words when it has no line: "done", "not reached". */
  outcome: string;
  /** Present for reached cards; the panel shows them. */
  details?: FlowRunDetails;
}

export interface FlowRunDetails {
  words: RunWords;
  times?: RunDetailsTimes;
}

/** A Run laid over a flow model, keyed by flow node id and flow edge id. */
export interface FlowRun {
  entry: AutomationHistoryEntry;
  nodes: ReadonlyMap<string, FlowRunNode>;
  edges: ReadonlyMap<string, RunPath>;
  /** Where a failed, interrupted or running Run is, and what Jump says. */
  stuck?: { id: string; label: string };
  /** One sentence for the whole entry: when, and how it went. */
  summary: string;
}

/** The names and times the Run wording needs. */
export interface FlowRunWording {
  refs: PlainFacts & ReadReferences;
  now: Date;
  /** The household's IANA zone; undefined uses this device's. */
  zone: string | undefined;
}

const reachedStates = new Set<RunNodeState>([
  "done",
  "failed",
  "running",
  "interrupted",
  "skipped",
]);

const entryStart = (entry: AutomationHistoryEntry) =>
  entry.kind === "run" ? entry.run.started_at : entry.skip.skipped_at;

/** A Step's household name, as its card names it. */
const runStepName =
  (refs: FlowRunWording["refs"], snapshot: AutomationDefinition) =>
  (id: string): string => {
    const step = snapshotStep(snapshot, id);
    if (!step) {
      return id;
    }
    const text = (phrase: Parameters<typeof phraseText>[0]) =>
      phraseText(phrase, refs.entityLabel, refs.childName);
    if (step.kind === "if") {
      return text(plainCondition(refs, step.conditions, [], snapshot.triggers));
    }
    if (step.kind === "choose") {
      return "Do the first of these that applies";
    }
    const wording = plainStep(refs, step);
    if (wording) {
      return text(wording.phrase);
    }
    const kind = stepKindText(step.kind);
    return `${kind.charAt(0).toUpperCase()}${kind.slice(1)}`;
  };

const lineOf = (
  refs: FlowRunWording["refs"],
  line: CardLine | undefined
): FlowRunNode["line"] =>
  line && {
    tone: line.tone,
    text: phraseText(line.words, refs.entityLabel, refs.childName),
    pending: Boolean(line.pending),
  };

/** The node and its details, without visible words when it wasn't reached. */
const node = (
  state: RunNodeState,
  card: {
    line?: FlowRunNode["line"];
    details?: FlowRunDetails;
  } = {}
): FlowRunNode => ({
  state,
  outcome: outcomeName[state],
  ...(card.line ? { line: card.line } : {}),
  ...(reachedStates.has(state) && card.details
    ? { details: card.details }
    : {}),
});

const startNode = (
  ctx: FlowRunWording,
  overlay: RunOverlay,
  snapshot: AutomationDefinition
) => {
  const late =
    overlay.skipReason === "automation_busy" ||
    overlay.skipReason === "stale_fact"
      ? overlay.skipReason
      : undefined;
  return node(overlay.nodes.get(graphStartId)?.state ?? "done", {
    line: lineOf(
      ctx.refs,
      startCardLine(overlay.cause, snapshot.triggers, overlay.skipReason)
    ),
    details: {
      words: late
        ? startSkipWords(late, "")
        : {
            tone: "ok",
            outcome: overlay.entry.kind === "run" ? "Started" : "Matched",
            evidence: causeWords(
              ctx.refs,
              overlay.cause,
              snapshot.triggers,
              ctx.zone
            ),
          },
      times: { started: entryStart(overlay.entry) },
    },
  });
};

const admissionNode = (
  ctx: FlowRunWording,
  overlay: RunOverlay,
  condition: AutomationBranchCondition
) => {
  const state = overlay.nodes.get(graphAdmissionId)?.state ?? "not-reached";
  if (overlay.admission === "not-configured" || state === "not-reached") {
    return node(state);
  }
  const { entry } = overlay;
  const decision =
    entry.kind === "run"
      ? entry.run.condition_decision
      : entry.skip.condition_decision;
  const evaluatedAt =
    decision.mode === "evaluated"
      ? decision.evaluation.evaluated_at
      : entryStart(entry);
  const results = [...overlay.admissionResults.values()];
  return node(state, {
    line: lineOf(
      ctx.refs,
      admissionCardLine(
        ctx.refs,
        overlay.admission,
        condition,
        results,
        evaluatedAt
      )
    ),
    details: {
      words: admissionWords(
        ctx.refs,
        overlay.admission,
        condition,
        results,
        ""
      ),
      times: { started: evaluatedAt },
    },
  });
};

const stepNode = (
  ctx: FlowRunWording,
  overlay: RunOverlay,
  snapshot: AutomationDefinition,
  id: string
) => {
  const run = overlay.nodes.get(id);
  if (!run) {
    return;
  }
  const { execution } = run;
  if (!execution) {
    return node(run.state);
  }
  const stepOf = (stepId: string) => snapshotStep(snapshot, stepId);
  return node(run.state, {
    line: lineOf(
      ctx.refs,
      executionCardLine(
        ctx.refs,
        execution,
        snapshot,
        stepOf,
        ctx.now,
        ctx.zone
      )
    ),
    details: {
      words: executionWords(
        ctx.refs,
        execution,
        snapshot,
        stepOf,
        ctx.now,
        ctx.zone
      ),
      // A Wait's evidence already says how long it waited.
      times:
        execution.kind === "delay" || !execution.completed_at
          ? { started: execution.started_at }
          : {
              started: execution.started_at,
              completed: execution.completed_at,
            },
    },
  });
};

const endNode = (overlay: RunOverlay) => {
  const state = overlay.nodes.get(graphEndId)?.state;
  return state ? node(state) : undefined;
};

const stuckOf = (overlay: RunOverlay): FlowRun["stuck"] => {
  if (overlay.entry.kind !== "run") {
    return;
  }
  if (overlay.runningAt) {
    return { id: overlay.runningAt, label: "Jump to where it is" };
  }
  return overlay.stoppedAt
    ? { id: overlay.stoppedAt, label: "Jump to where it stopped" }
    : undefined;
};

/**
 * Lay a history entry over a flow model drawn from `snapshot`, the definition
 * the entry ran on. Node ids are shared with the Run model; each edge reads
 * the connector it stands for.
 */
export const describeFlowRun = (
  model: FlowModel,
  snapshot: AutomationDefinition,
  entry: AutomationHistoryEntry,
  ctx: FlowRunWording
): FlowRun => {
  const graph = describeAutomationGraph(snapshot);
  const overlay = describeRunOnGraph(graph, entry);
  const nodes = new Map<string, FlowRunNode>();
  for (const flowNode of model.nodes) {
    const { data, id } = flowNode;
    let run: FlowRunNode | undefined;
    switch (data.kind) {
      case "start": {
        run = startNode(ctx, overlay, snapshot);
        break;
      }
      case "admission": {
        run = admissionNode(ctx, overlay, data.condition);
        break;
      }
      case "step":
      case "check": {
        run = stepNode(ctx, overlay, snapshot, id);
        break;
      }
      case "stop": {
        const state = overlay.nodes.get(graphSkipId)?.state;
        run = state ? node(state) : undefined;
        break;
      }
      case "end":
      case "omitted": {
        run = endNode(overlay);
        break;
      }
      default:
    }
    if (run) {
      nodes.set(id, run);
    }
  }
  const edges = new Map<string, RunPath>();
  for (const edge of model.edges) {
    const { run } = edge;
    let path: RunPath | undefined;
    if ("into" in run) {
      path = overlay.into.get(run.into);
    } else if ("side" in run) {
      path = overlay.sides.get(run.side);
    } else {
      path = overlay.exits.get(run.exit);
    }
    edges.set(edge.id, path ?? "not-taken");
  }
  const stuck = stuckOf(overlay);
  return {
    entry,
    nodes,
    edges,
    ...(stuck ? { stuck } : {}),
    summary: runSummary({
      entry,
      at: overlay.stoppedAt ?? overlay.runningAt,
      total: graphSteps(graph).length,
      stepName: runStepName(ctx.refs, snapshot),
      now: ctx.now,
      zone: ctx.zone,
    }),
  };
};
