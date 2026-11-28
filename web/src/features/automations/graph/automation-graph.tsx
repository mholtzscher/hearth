import { useId, useState } from "react";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";

import type { JsonPath } from "../../../api/automation-json";
import { automationJsonSource } from "../../../api/automation-json";
import type {
  AutomationBranchCondition,
  AutomationDefinition,
  AutomationHistoryEntry,
  AutomationTrigger,
} from "../../../api/types";
import { cn } from "../../../lib/utils";
import { useMinuteClock } from "../../views/cards/observation";
import {
  ChoosePathTitle,
  ConditionText,
  InitialVariables,
  readLinkClass,
  readWording,
  StepCopy,
  stepKindText,
  TriggerText,
} from "../automation-read";
import { useAutomationReferences } from "../automation-references";
import type { AutomationReferences } from "../automation-references";
import { assertNever } from "../definition-tree";
import { readAutomationDocument } from "../document";
import type { AutomationDocument } from "../document";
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
import type { Phrase } from "../plain-wording";
import {
  admissionCardLine,
  executionCardLine,
  outcomeName,
  startCardLine,
} from "../run-card-lines";
import type { CardLine } from "../run-card-lines";
import { snapshotStep } from "../run-evidence";
import { GraphFork, graphForkWidth, graphSideWidth } from "./graph-fork";
import type { GraphForkSide } from "./graph-fork";
import {
  describeAutomationGraph,
  graphAdmissionId,
  graphEndId,
  graphStartId,
  sideRejoins,
} from "./graph-model";
import type {
  GraphFork as GraphForkModel,
  GraphLinearStep,
  GraphNode as GraphNodeModel,
  GraphSequence as GraphSequenceModel,
  GraphSide,
} from "./graph-model";
import { GraphNode } from "./graph-node";
import type {
  GraphNodeDetails,
  GraphNodeKind,
  GraphNodeState,
  GraphNodeStatus,
} from "./graph-node";
import { GraphSequence } from "./graph-sequence";
import type { GraphSequenceItem } from "./graph-sequence";
import { PlainPhrase } from "./plain-phrase";
import { RunDetails } from "./run-details";
import type { RunDetailsTimes } from "./run-details";
import { describeRunOnGraph, graphSteps } from "./run-overlay";
import type { RunNodeState, RunOverlay } from "./run-overlay";

/**
 * `plain` words the plan for the household and falls back to the exact
 * wording for any part it does not recognise; `exact` shows precisely what is
 * configured, in the read view's wording.
 */
export type AutomationGraphWording = "plain" | "exact";

/** Exact-mode words the read view has no counterpart for. */
const exactWording = {
  noDefault: "No Default; continue when nothing matches.",
  check: "Check",
  pass: "True",
  skip: "False or unknown · Skip: no Run starts.",
  end: "End",
} as const;

/** Household words for the graph's own structure. */
const plainWording = {
  manualOnly: "Only when someone starts it, or another Automation runs it",
  or: "Or ",
  choose: "Do the first of these that applies",
  yes: "Yes",
  no: "No",
  noCarryOn: "No: carry on",
  nothingHappens: "No: nothing happens",
  ifBranch: "If ",
  otherwise: "Otherwise",
  otherwiseCarryOn: "Otherwise: carry on",
  check: "Check",
  end: "End",
  stepsOmitted:
    "Steps not shown: a Skip keeps only its Triggers and Only if check",
} as const;

const plainKindLabel: Partial<Record<GraphLinearStep["kind"], string>> = {
  command: "Action",
  delay: "Wait",
  notification: "Message",
  sub_automation: "Runs another Automation",
};

const stepKind: Record<GraphLinearStep["kind"], GraphNodeKind> = {
  command: "action",
  function: "action",
  delay: "wait",
  notification: "message",
  sub_automation: "automation",
  set_variables: "data",
  read_state: "data",
};

interface RunContext {
  overlay: RunOverlay;
  snapshot: AutomationDefinition;
  now: Date;
  /** A Skip drawn without its revision's Steps, which it does not retain. */
  stepsOmitted: boolean;
  /** The node whose details are open; one at a time. */
  selected?: string;
  select: (id: string | undefined) => void;
}

interface GraphContext {
  refs: AutomationReferences;
  wording: AutomationGraphWording;
  triggers: readonly AutomationTrigger[];
  run?: RunContext;
}

const nodeStates: Record<RunNodeState, GraphNodeState> = {
  done: "done",
  failed: "failed",
  running: "running",
  interrupted: "interrupted",
  skipped: "skipped",
  "not-reached": "not-reached",
  upcoming: "upcoming",
};

/** What a drawn Run adds to a card: its state, at most one line, and details. */
interface RunCardProps {
  state?: GraphNodeState;
  status?: GraphNodeStatus;
  outcome?: string;
  details?: GraphNodeDetails;
}

const runStepOf = (run: RunContext) => (id: string) =>
  snapshotStep(run.snapshot, id);

/** When the entry began: a Run's start, or the moment a Skip was recorded. */
const entryStart = (run: RunContext) => {
  const { entry } = run.overlay;
  return entry.kind === "run" ? entry.run.started_at : entry.skip.skipped_at;
};

/**
 * A card in a drawn Run. A reached card opens details with what its one line
 * leaves out; an unreached card says nothing visible and opens nothing.
 */
const runCard = (
  ctx: GraphContext,
  id: string,
  card: {
    state: RunNodeState;
    line?: CardLine;
    words?: RunWords;
    times?: RunDetailsTimes;
    exact?: ReactNode;
    name: string;
  }
): RunCardProps => {
  const { run } = ctx;
  if (!run) {
    return {};
  }
  const reached = card.state !== "not-reached" && card.state !== "upcoming";
  return {
    state: nodeStates[card.state],
    outcome: outcomeName[card.state],
    ...(card.line
      ? {
          status: {
            tone: card.line.tone,
            words: <PlainPhrase ctx={ctx.refs} phrase={card.line.words} />,
            ...(card.line.pending ? { pending: true } : {}),
          },
        }
      : {}),
    ...(reached && card.words
      ? {
          details: {
            label: `Details: ${card.name}`,
            description: card.name,
            open: run.selected === id,
            onOpenChange: (open: boolean) => run.select(open ? id : undefined),
            content: (
              <RunDetails
                refs={ctx.refs}
                words={card.words}
                times={card.times}
                exact={card.exact}
              />
            ),
          },
        }
      : {}),
  };
};

/** A Step's or branching Step's card, from its execution row when it has one. */
const executionCard = (
  ctx: GraphContext,
  id: string,
  exact: ReactNode
): RunCardProps => {
  const { run } = ctx;
  const node = run?.overlay.nodes.get(id);
  if (!run || !node) {
    return {};
  }
  const name = stepName(ctx, run.snapshot)(id);
  const { execution } = node;
  if (!execution) {
    return runCard(ctx, id, { state: node.state, name });
  }
  return runCard(ctx, id, {
    state: node.state,
    name,
    exact,
    line: executionCardLine(
      ctx.refs,
      execution,
      run.snapshot,
      runStepOf(run),
      run.now
    ),
    words: executionWords(
      ctx.refs,
      execution,
      run.snapshot,
      runStepOf(run),
      run.now
    ),
    times: {
      started: execution.started_at,
      ...(execution.completed_at ? { completed: execution.completed_at } : {}),
      ...(execution.kind === "delay" ? { spanLabel: "Waited" } : {}),
    },
  });
};

const startCard = (ctx: GraphContext, exact: ReactNode): RunCardProps => {
  const { run } = ctx;
  if (!run) {
    return {};
  }
  const { overlay } = run;
  const late =
    overlay.skipReason === "automation_busy" ||
    overlay.skipReason === "stale_fact"
      ? overlay.skipReason
      : undefined;
  const cause = causeWords(ctx.refs, overlay.cause, ctx.triggers);
  return runCard(ctx, graphStartId, {
    state: overlay.nodes.get(graphStartId)?.state ?? "done",
    name: "When",
    exact,
    line: startCardLine(overlay.cause, ctx.triggers, overlay.skipReason),
    words: late
      ? startSkipWords(late, "")
      : {
          tone: "ok",
          outcome: overlay.entry.kind === "run" ? "Started" : "Matched",
          evidence: cause,
        },
    times: { started: entryStart(run) },
  });
};

const admissionCard = (
  ctx: GraphContext,
  condition: AutomationBranchCondition,
  exact: ReactNode
): RunCardProps => {
  const { run } = ctx;
  if (!run) {
    return {};
  }
  const { overlay } = run;
  const state = overlay.nodes.get(graphAdmissionId)?.state ?? "not-reached";
  const name = `Only if: ${phraseText(
    conditionPhrase(ctx, condition, ["conditions"]),
    ctx.refs.entityLabel,
    ctx.refs.childName
  )}`;
  if (overlay.admission === "not-configured" || state === "not-reached") {
    return runCard(ctx, graphAdmissionId, { state, name });
  }
  const { entry } = overlay;
  const decision =
    entry.kind === "run"
      ? entry.run.condition_decision
      : entry.skip.condition_decision;
  const evaluatedAt =
    decision.mode === "evaluated"
      ? decision.evaluation.evaluated_at
      : entryStart(run);
  const nodes = [...overlay.admissionResults.values()];
  return runCard(ctx, graphAdmissionId, {
    state,
    name,
    exact,
    line: admissionCardLine(
      ctx.refs,
      overlay.admission,
      condition,
      nodes,
      evaluatedAt
    ),
    words: admissionWords(ctx.refs, overlay.admission, condition, nodes, ""),
    times: { started: evaluatedAt },
  });
};

const endCard = (ctx: GraphContext): RunCardProps => {
  const { run } = ctx;
  const state = run?.overlay.nodes.get(graphEndId)?.state;
  if (!run || !state) {
    return {};
  }
  const { entry } = run.overlay;
  return runCard(ctx, graphEndId, {
    state,
    name: "End",
    ...(entry.kind === "run" && entry.run.status === "succeeded"
      ? {
          words: { tone: "ok", outcome: "Finished" },
          times: { started: entry.run.completed_at },
        }
      : {}),
  });
};

const conditionPhrase = (
  ctx: GraphContext,
  condition: Parameters<typeof plainCondition>[1],
  path: JsonPath
): Phrase => plainCondition(ctx.refs, condition, path, ctx.triggers);

const ChildMissing = ({ ctx, id }: { ctx: GraphContext; id: string }) =>
  ctx.refs.childMissing(id) && (
    <span className="text-muted-foreground block">
      {readWording.childMissing}
    </span>
  );

const ExactStepText = ({
  ctx,
  step,
  path,
}: {
  ctx: GraphContext;
  step: GraphLinearStep;
  path: JsonPath;
}) => {
  if (step.kind !== "sub_automation") {
    return <StepCopy ctx={ctx.refs} step={step} path={path} />;
  }
  return (
    <>
      Run{" "}
      <Link
        className={readLinkClass}
        to={`/automations/${encodeURIComponent(step.automation_id)}`}
        title={step.automation_id}
      >
        {ctx.refs.childName(step.automation_id) ?? step.automation_id}
      </Link>
      <ChildMissing ctx={ctx} id={step.automation_id} />
    </>
  );
};

const StepNode = ({
  ctx,
  node,
}: {
  ctx: GraphContext;
  node: Extract<GraphNodeModel, { type: "step" }>;
}) => {
  const { step } = node;
  const wording =
    ctx.wording === "plain" ? plainStep(ctx.refs, step) : undefined;
  const plainLabel =
    ctx.wording === "plain" ? plainKindLabel[step.kind] : undefined;
  // Functions have no household meaning, so plain wording keeps them quiet.
  const kind =
    ctx.wording === "plain" && step.kind === "function"
      ? "data"
      : stepKind[step.kind];
  const run = executionCard(
    ctx,
    node.id,
    <ExactStepText ctx={ctx} step={step} path={node.path} />
  );
  return (
    <GraphNode
      kind={kind}
      label={
        plainLabel ?? (
          <span className="capitalize">{stepKindText(step.kind)}</span>
        )
      }
      nodeId={node.id}
      {...run}
    >
      {wording ? (
        <>
          <PlainPhrase ctx={ctx.refs} phrase={wording.phrase} />
          {wording.detail && (
            <span className="text-muted-foreground block">
              <PlainPhrase ctx={ctx.refs} phrase={wording.detail} />
            </span>
          )}
          {step.kind === "sub_automation" && (
            <ChildMissing ctx={ctx} id={step.automation_id} />
          )}
        </>
      ) : (
        <ExactStepText ctx={ctx} step={step} path={node.path} />
      )}
    </GraphNode>
  );
};

const TriggerLine = ({
  ctx,
  trigger,
  path,
  index,
}: {
  ctx: GraphContext;
  trigger: AutomationTrigger;
  path: JsonPath;
  index: number;
}) => {
  const phrase =
    ctx.wording === "plain" ? plainTrigger(ctx.refs, trigger) : undefined;
  if (phrase) {
    return (
      <PlainPhrase
        ctx={ctx.refs}
        phrase={index > 0 ? [plainWording.or, ...phrase] : phrase}
      />
    );
  }
  return (
    <>
      {index > 0 && "Or "}
      <TriggerText ctx={ctx.refs} trigger={trigger} path={path} /> · Trigger{" "}
      {trigger.id}
    </>
  );
};

const StartNode = ({
  ctx,
  node,
}: {
  ctx: GraphContext;
  node: Extract<GraphNodeModel, { type: "start" }>;
}) => {
  const plain = ctx.wording === "plain";
  const matched = ctx.run?.overlay.matchedTriggerIds;
  const exact =
    node.triggers.length > 0 ? (
      <ul className="m-0 list-none p-0">
        {node.triggers.map(({ trigger, path }) => (
          <li key={trigger.id}>
            <TriggerText ctx={ctx.refs} trigger={trigger} path={path} /> ·
            Trigger {trigger.id}
          </li>
        ))}
      </ul>
    ) : (
      readWording.manualOnly
    );
  return (
    <GraphNode
      kind="start"
      label="When"
      nodeId={node.id}
      {...startCard(ctx, exact)}
    >
      {node.triggers.length > 0 ? (
        <ul className="m-0 list-none p-0">
          {node.triggers.map(({ trigger, path }, index) => {
            const started = matched?.includes(trigger.id);
            return (
              <li
                key={trigger.id}
                data-matched={matched ? started : undefined}
                className="data-[matched=false]:text-muted-foreground"
              >
                <TriggerLine
                  ctx={ctx}
                  trigger={trigger}
                  path={path}
                  index={index}
                />
                {started && <span className="sr-only"> (started it)</span>}
              </li>
            );
          })}
        </ul>
      ) : (
        (plain ? plainWording : readWording).manualOnly
      )}
      <InitialVariables ctx={ctx.refs} />
    </GraphNode>
  );
};

const EndNode = ({
  ctx,
  node,
}: {
  ctx: GraphContext;
  node: Extract<GraphNodeModel, { type: "end" }>;
}) => {
  const plain = ctx.wording === "plain";
  const { run } = ctx;
  if (run?.stepsOmitted) {
    return (
      <GraphNode kind="end" nodeId={node.id} state="not-reached">
        {plainWording.stepsOmitted}
      </GraphNode>
    );
  }
  return (
    <GraphNode kind="end" nodeId={node.id} {...endCard(ctx)}>
      {(plain ? plainWording : exactWording).end}
    </GraphNode>
  );
};

const NodeView = ({
  ctx,
  node,
}: {
  ctx: GraphContext;
  node: GraphNodeModel;
}) => {
  switch (node.type) {
    case "start": {
      return <StartNode ctx={ctx} node={node} />;
    }
    case "step": {
      return <StepNode ctx={ctx} node={node} />;
    }
    case "stop": {
      // The admission check draws its stop as a stub; this box is for any other end.
      return (
        <GraphNode kind="stop" label="Skip" nodeId={node.id}>
          No Run starts.
        </GraphNode>
      );
    }
    case "end": {
      return <EndNode ctx={ctx} node={node} />;
    }
    default: {
      return assertNever(node);
    }
  }
};

const sideLabel = (ctx: GraphContext, side: GraphSide): ReactNode => {
  const empty = side.sequence.length === 0;
  const plain = ctx.wording === "plain";
  switch (side.kind) {
    case "then": {
      return plain ? plainWording.yes : readWording.thenSide;
    }
    case "else": {
      if (plain) {
        return empty ? plainWording.noCarryOn : plainWording.no;
      }
      return empty ? readWording.noElse : readWording.elseSide;
    }
    case "branch": {
      return plain ? (
        <>
          {plainWording.ifBranch}
          <PlainPhrase
            ctx={ctx.refs}
            phrase={conditionPhrase(ctx, side.condition, side.path)}
            capitalize={false}
          />
        </>
      ) : (
        <ChoosePathTitle
          ctx={ctx.refs}
          index={side.index}
          condition={side.condition}
          path={side.path}
        />
      );
    }
    case "default": {
      if (plain) {
        return empty ? plainWording.otherwiseCarryOn : plainWording.otherwise;
      }
      return empty ? exactWording.noDefault : readWording.defaultSide;
    }
    case "pass": {
      return plain ? plainWording.yes : exactWording.pass;
    }
    case "skip": {
      return plain ? plainWording.nothingHappens : exactWording.skip;
    }
    default: {
      return assertNever(side);
    }
  }
};

/** Items and the width their widest fork asks for, so a side can make room for it. */
const sequenceItems = (
  ctx: GraphContext,
  sequence: GraphSequenceModel
): { items: GraphSequenceItem[]; width: number } => {
  let width = graphSideWidth;
  const items = sequence.map((item): GraphSequenceItem => {
    const taken = ctx.run?.overlay.into.get(item.id) ?? "unknown";
    if (item.type !== "fork") {
      return {
        id: item.id,
        taken,
        content: <NodeView ctx={ctx} node={item} />,
      };
    }
    const sides = forkSides(ctx, item);
    // The side's own 12px padding on each side surrounds the inner fork.
    width = Math.max(width, graphForkWidth(sides) + 24);
    return {
      id: item.id,
      taken,
      content: <ForkView ctx={ctx} fork={item} sides={sides} />,
    };
  });
  return { items, width };
};

const forkSides = (ctx: GraphContext, fork: GraphForkModel): GraphForkSide[] =>
  fork.sides.map((side) => {
    const label = sideLabel(ctx, side);
    const taken = ctx.run?.overlay.sides.get(side.id) ?? "unknown";
    const ends =
      side.sequence.length > 0 &&
      side.sequence.every((item) => item.type === "stop");
    if (ends) {
      // A side that only stops is drawn as a stub, not a box.
      return {
        id: side.id,
        label,
        items: [],
        rejoins: false,
        taken,
        endNodeId: side.sequence[0]?.id,
      };
    }
    const { items, width } = sequenceItems(ctx, side.sequence);
    return {
      id: side.id,
      label,
      items,
      rejoins: sideRejoins(side),
      taken,
      maxWidth: width,
    };
  });

const ForkView = ({
  ctx,
  fork,
  sides,
}: {
  ctx: GraphContext;
  fork: GraphForkModel;
  sides: GraphForkSide[];
}) => {
  const { check } = fork;
  const plain = ctx.wording === "plain";
  switch (check.type) {
    case "admission": {
      const run = admissionCard(
        ctx,
        check.condition,
        <ConditionText
          ctx={ctx.refs}
          condition={check.condition}
          path={check.path}
        />
      );
      return (
        <GraphFork
          label="Only if"
          {...run}
          check={
            plain ? (
              <PlainPhrase
                ctx={ctx.refs}
                phrase={conditionPhrase(ctx, check.condition, check.path)}
              />
            ) : (
              <ConditionText
                ctx={ctx.refs}
                condition={check.condition}
                path={check.path}
              />
            )
          }
          nodeId={fork.id}
          sides={sides}
        />
      );
    }
    case "if":
    case "choose": {
      let text: ReactNode = (
        <StepCopy ctx={ctx.refs} step={check.step} path={check.path} />
      );
      if (plain) {
        text =
          check.type === "if" ? (
            <PlainPhrase
              ctx={ctx.refs}
              phrase={conditionPhrase(ctx, check.step.conditions, [
                ...check.path,
                "conditions",
              ])}
            />
          ) : (
            plainWording.choose
          );
      }
      const run = executionCard(
        ctx,
        fork.id,
        <StepCopy ctx={ctx.refs} step={check.step} path={check.path} />
      );
      return (
        <GraphFork
          label={(plain ? plainWording : exactWording).check}
          {...run}
          check={text}
          nodeId={fork.id}
          sides={sides}
        />
      );
    }
    default: {
      return assertNever(check);
    }
  }
};

/** A Step's household name for the summary sentence and details, or its kind. */
const stepName =
  (ctx: GraphContext, snapshot: AutomationDefinition) => (id: string) => {
    const step = snapshotStep(snapshot, id);
    if (!step) {
      return id;
    }
    const text = (phrase: Phrase) =>
      phraseText(phrase, ctx.refs.entityLabel, ctx.refs.childName);
    if (step.kind === "if") {
      return text(plainCondition(ctx.refs, step.conditions, [], ctx.triggers));
    }
    if (step.kind === "choose") {
      return plainWording.choose;
    }
    const wording = plainStep(ctx.refs, step);
    if (wording) {
      return text(wording.phrase);
    }
    // No household form: the Step's kind, as its card's label names it.
    const kind = stepKindText(step.kind);
    return `${kind.charAt(0).toUpperCase()}${kind.slice(1)}`;
  };

const GraphBody = ({
  document,
  entityLabels,
  wording,
  labelledBy,
  historyEntry,
  stepsOmitted,
}: {
  document: AutomationDocument;
  entityLabels?: ReadonlyMap<string, string>;
  wording: AutomationGraphWording;
  labelledBy: string;
  historyEntry?: AutomationHistoryEntry;
  stepsOmitted: boolean;
}) => {
  const summaryId = useId();
  const [selected, setSelected] = useState<string>();
  const refs = useAutomationReferences(document, entityLabels);
  // "Today" for run times follows the cards' minute clock.
  const now = new Date(useMinuteClock());
  const graph = describeAutomationGraph(document.definition);
  const overlay = historyEntry && describeRunOnGraph(graph, historyEntry);
  const ctx: GraphContext = {
    refs,
    wording,
    triggers: document.definition.triggers,
    ...(overlay
      ? {
          run: {
            overlay,
            snapshot: document.definition,
            now,
            stepsOmitted,
            ...(selected ? { selected } : {}),
            select: setSelected,
          },
        }
      : {}),
  };
  const { items } = sequenceItems(ctx, graph.sequence);
  return (
    <>
      {overlay && (
        <p
          id={summaryId}
          data-slot="automation-graph-summary"
          className="text-label text-gray-9 m-0 mb-4"
        >
          {runSummary({
            entry: overlay.entry,
            at: overlay.stoppedAt ?? overlay.runningAt,
            total: graphSteps(graph).length,
            stepName: stepName(ctx, document.definition),
            now,
          })}
        </p>
      )}
      <GraphSequence labelledBy={labelledBy} items={items} />
    </>
  );
};

/**
 * The definition a history entry is drawn on: a Run's own snapshot; for a
 * Skip, which keeps no snapshot, the given document when it is the revision the
 * Skip matched, else only what the Skip retains (its matched Triggers and the
 * admission Conditions it decided on).
 */
const drawnDocument = (
  document: AutomationDocument,
  entry: AutomationHistoryEntry | undefined,
  revision: number | undefined
): {
  document: AutomationDocument;
  stepsOmitted: boolean;
  validate: boolean;
} => {
  if (!entry) {
    return { document, stepsOmitted: false, validate: true };
  }
  if (entry.kind === "run") {
    return {
      document: {
        source: automationJsonSource(entry.run.snapshot),
        definition: entry.run.snapshot,
      },
      stepsOmitted: false,
      validate: true,
    };
  }
  const { skip } = entry;
  if (revision === skip.revision) {
    return { document, stepsOmitted: false, validate: true };
  }
  const decision = skip.condition_decision;
  const definition: AutomationDefinition = {
    name: skip.automation_name,
    enabled: true,
    triggers: skip.matched_triggers,
    ...(decision.mode === "not_configured"
      ? {}
      : { conditions: decision.snapshot }),
    steps: [],
  };
  // Core retained this evidence; it is not an authored definition to validate.
  return {
    document: { source: automationJsonSource(definition), definition },
    stepsOmitted: true,
    validate: false,
  };
};

interface AutomationGraphProps {
  /** The definition, with the exact source its literal values are shown from. */
  document: AutomationDocument;
  /** Household wording by default; `exact` shows precisely what is configured. */
  wording?: AutomationGraphWording;
  /** The level of the graph's own heading, which names the Automation. */
  headingLevel?: 2 | 3 | 4;
  /** Entity names the host already has; without them the graph reads them from Core. */
  entityLabels?: ReadonlyMap<string, string>;
  /**
   * A retained Run or Skip to draw: its path in orange and each reached
   * node's outcome. A Run is drawn on its own snapshot, not on `document`.
   */
  historyEntry?: AutomationHistoryEntry;
  /** The revision `document` is at, so a Skip of that revision can show its Steps. */
  documentRevision?: number;
  className?: string;
}

/**
 * An Automation's plan as a top-to-bottom diagram: its Triggers, admission
 * check, Steps with their branches, and end. It fills its container's width.
 * Node and side ids follow `describeAutomationGraph`.
 */
export const AutomationGraph = ({
  document,
  wording = "plain",
  headingLevel = 3,
  entityLabels,
  historyEntry,
  documentRevision,
  className,
}: AutomationGraphProps) => {
  const headingId = useId();
  const Heading = `h${headingLevel}` as const;
  const drawn = drawnDocument(document, historyEntry, documentRevision);
  let valid: AutomationDocument | undefined = drawn.validate
    ? undefined
    : drawn.document;
  let message = "Invalid definition";
  if (drawn.validate) {
    try {
      valid = readAutomationDocument(drawn.document.source);
    } catch (error) {
      if (error instanceof Error) {
        ({ message } = error);
      }
    }
  }
  return (
    <section
      aria-labelledby={valid ? headingId : undefined}
      aria-label={valid ? undefined : "Automation graph"}
      data-slot="automation-graph"
      data-wording={wording}
      data-history={historyEntry?.kind}
      className={cn("min-w-0 [overflow-wrap:anywhere]", className)}
    >
      {valid ? (
        <>
          <Heading id={headingId} className="text-body m-0 mb-4 font-semibold">
            {valid.definition.name}
          </Heading>
          <GraphBody
            document={valid}
            entityLabels={entityLabels}
            wording={wording}
            labelledBy={headingId}
            historyEntry={historyEntry}
            stepsOmitted={drawn.stepsOmitted}
          />
        </>
      ) : (
        <p className="text-label text-destructive m-0" role="alert">
          This Automation cannot be shown: {message}
        </p>
      )}
    </section>
  );
};
