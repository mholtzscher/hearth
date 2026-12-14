import type { JsonPath } from "../../../api/automation-json";
import type {
  AutomationBranchCondition,
  AutomationDefinition,
  AutomationHistoryEntry,
  AutomationStep,
  AutomationTrigger,
} from "../../../api/types";
import type { ReadReferences } from "../automation-read";
import { stepKindText } from "../automation-read";
import {
  graphAdmissionId,
  graphEndId,
  graphSkipId,
  graphStartId,
} from "../graph/graph-model";
import type { RunDetailsTimes } from "../graph/run-details";
import { describeRunOnGraph } from "../graph/run-overlay";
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
import { plainCondition, plainStep, plainTrigger } from "../plain-wording";
import type { PlainFacts } from "../plain-wording";
import {
  admissionCardLine,
  executionCardLine,
  outcomeName,
  startCardLine,
} from "../run-card-lines";
import type { CardLine } from "../run-card-lines";
import { delayDueAt } from "../run-evidence";
import type { FlowModel } from "./flow-model";

/** What a drawn Run adds to one card. */
export interface FlowRunNode {
  state: RunNodeState;
  /** Evidence for the card's accessible name and border. */
  line?: { tone: CardLine["tone"]; text: string };
  /** Spoken after the card's words when it has no line: "done", "not reached". */
  outcome: string;
  /** Present for reached cards; the panel shows them. */
  details?: FlowRunDetails;
}

export const runBorderTone = (
  run: FlowRunNode | undefined
): CardLine["tone"] | undefined => {
  switch (run?.state) {
    case "done": {
      return run.line?.tone ?? "ok";
    }
    case "failed": {
      return run.line?.tone ?? "error";
    }
    case "running": {
      return "info";
    }
    case "interrupted":
    case "skipped": {
      return "warn";
    }
    default: {
      return undefined;
    }
  }
};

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
const runStepName = (
  refs: FlowRunWording["refs"],
  step: AutomationStep,
  triggers: readonly AutomationTrigger[]
): string => {
  const text = (phrase: Parameters<typeof phraseText>[0]) =>
    phraseText(phrase, refs.entityLabel, refs.childName);
  if (step.kind === "if") {
    return text(plainCondition(refs, step.conditions, [], triggers));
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
  };

/** Only reached cards have details. */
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

const skipRequest = (overlay: RunOverlay) => {
  if (overlay.entry.kind !== "skip") {
    return;
  }
  if (overlay.cause.kind === "manual") {
    return "Requested by hand";
  }
  if (overlay.cause.kind === "invocation") {
    return "Requested by another Automation";
  }
};

const summaryCause = (
  { refs }: FlowRunWording,
  overlay: RunOverlay,
  snapshot: AutomationDefinition,
  unmatched: number
) => {
  if (unmatched !== snapshot.triggers.length) {
    return;
  }
  // A triggerless Start carries the cause unless a Skip warning takes its place.
  if (!unmatched && overlay.nodes.get(graphStartId)?.state !== "skipped") {
    return;
  }
  if (overlay.entry.kind === "skip") {
    return skipRequest(overlay);
  }
  const cause = causeWords(refs, overlay.cause, snapshot.triggers);
  return phraseText(cause, refs.entityLabel, refs.childName);
};

const startNode = (
  ctx: FlowRunWording,
  overlay: RunOverlay,
  snapshot: AutomationDefinition,
  trigger: AutomationTrigger | undefined
) => {
  const { cause, matchedTriggerIds, skipReason } = overlay;
  if (trigger && !matchedTriggerIds.includes(trigger.id)) {
    return node("not-reached");
  }
  const late =
    skipReason === "automation_busy" || skipReason === "stale_fact"
      ? skipReason
      : undefined;
  const state = overlay.nodes.get(graphStartId)?.state ?? "done";
  const request = skipRequest(overlay);
  if (request && !late) {
    return node(state, {
      line: { tone: "neutral", text: request },
      details: {
        words: { tone: "neutral", outcome: request },
        times: { started: entryStart(overlay.entry) },
      },
    });
  }
  const line = startCardLine(cause, snapshot.triggers, skipReason);
  return node(state, {
    line:
      lineOf(ctx.refs, line) ??
      (trigger ? { tone: "ok", text: "Matched" } : undefined),
    details: {
      words: late
        ? startSkipWords(late)
        : {
            tone: "ok",
            outcome: overlay.entry.kind === "run" ? "Started" : "Matched",
            evidence:
              trigger && overlay.entry.kind === "skip"
                ? plainTrigger(ctx.refs, trigger)
                : causeWords(ctx.refs, cause, snapshot.triggers),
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
      words: admissionWords(ctx.refs, overlay.admission, condition, results),
      times: { started: evaluatedAt },
    },
  });
};

const stepNode = (
  ctx: FlowRunWording,
  overlay: RunOverlay,
  triggers: readonly AutomationTrigger[],
  step: AutomationStep,
  stepPath: JsonPath
) => {
  const run = overlay.nodes.get(step.id);
  if (!run) {
    return;
  }
  const { execution } = run;
  if (!execution) {
    return node(run.state);
  }
  const times: RunDetailsTimes = { started: execution.started_at };
  if (execution.kind === "delay" && execution.phase === "succeeded") {
    times.showStartLabel = true;
  }
  if (
    execution.phase === "running" &&
    overlay.entry.kind === "run" &&
    overlay.entry.run.status === "running"
  ) {
    times.elapsedMs = Math.max(
      0,
      ctx.now.getTime() - Date.parse(times.started)
    );
  } else if (execution.completed_at) {
    if (execution.kind !== "delay") {
      times.completed = execution.completed_at;
    } else if (
      Date.parse(execution.completed_at) !== delayDueAt(execution, step)
    ) {
      // The header already shows the configured delay.
      times.completed = execution.completed_at;
      times.spanLabel = "Elapsed";
    }
  }
  return node(run.state, {
    line: lineOf(
      ctx.refs,
      executionCardLine(ctx.refs, execution, step, ctx.now, ctx.zone)
    ),
    details: {
      words: executionWords(
        ctx.refs,
        execution,
        step,
        stepPath,
        triggers,
        ctx.now,
        ctx.zone
      ),
      times,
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

const runEdges = (
  model: FlowModel,
  overlay: RunOverlay,
  unmatched: ReadonlySet<string>
) => {
  const edges = new Map<string, RunPath>();
  for (const edge of model.edges) {
    const { run } = edge;
    let path: RunPath | undefined;
    if (unmatched.has(edge.source)) {
      path = "not-taken";
    } else if ("into" in run) {
      path = overlay.into.get(run.into);
    } else if ("side" in run) {
      path = overlay.sides.get(run.side);
    } else {
      path = overlay.exits.get(run.exit);
    }
    edges.set(edge.id, path ?? "not-taken");
  }
  return edges;
};

/**
 * Lay a history entry over a flow model drawn from the definition
 * the entry ran on. Node ids are shared with the Run model; each edge reads
 * the connector it stands for.
 */
export const describeFlowRun = (
  model: FlowModel,
  entry: AutomationHistoryEntry,
  ctx: FlowRunWording
): FlowRun => {
  const { definition: snapshot, graph } = model;
  const overlay = describeRunOnGraph(graph, entry);
  const nodes = new Map<string, FlowRunNode>();
  const unmatched = new Set<string>();
  const atId = overlay.stoppedAt ?? overlay.runningAt;
  let at = atId;
  let total = 0;
  for (const flowNode of model.nodes) {
    const { data, id } = flowNode;
    let run: FlowRunNode | undefined;
    switch (data.kind) {
      case "start": {
        run = startNode(ctx, overlay, snapshot, data.trigger);
        if (run.state === "not-reached") {
          unmatched.add(id);
        }
        break;
      }
      case "admission": {
        run = admissionNode(ctx, overlay, data.condition);
        break;
      }
      case "step":
      case "check": {
        total += 1;
        if (id === atId) {
          at = runStepName(ctx.refs, data.step, snapshot.triggers);
        }
        run = stepNode(ctx, overlay, snapshot.triggers, data.step, data.path);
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
  const stuck = stuckOf(overlay);
  const summary = runSummary({
    entry,
    at,
    total,
    now: ctx.now,
    zone: ctx.zone,
  });
  const cause = summaryCause(ctx, overlay, snapshot, unmatched.size);
  return {
    entry,
    nodes,
    edges: runEdges(model, overlay, unmatched),
    ...(stuck ? { stuck } : {}),
    summary: cause ? `${cause} · ${summary}` : summary,
  };
};
