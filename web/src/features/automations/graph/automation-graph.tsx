import { useEffect, useId, useState } from "react";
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
import { Button } from "../../../components/button";
import { prefersReducedMotion } from "../../../lib/motion";
import { cn } from "../../../lib/utils";
import {
  deviceTimeNote,
  useHouseholdTime,
} from "../../household/household-settings";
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
import {
  groupActions,
  groupPhrase,
  offersSummary,
  openingFor,
  sideSummary,
  tailId,
  unreachedTail,
} from "./graph-fold";
import type { ActionGroup, FoldItem, GraphDetail } from "./graph-fold";
import { FoldButton, FoldedSides, FoldToolbar } from "./graph-folds";
import {
  GraphColumn,
  GraphFork,
  graphForkChain,
  graphForkWidth,
  graphSideWidth,
} from "./graph-fork";
import type { GraphForkSide } from "./graph-fork";
import { columnLanes, laneLevel, mergeChains, noChain } from "./graph-lanes";
import type { GraphChain } from "./graph-lanes";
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
export type { GraphDetail } from "./graph-fold";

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
  /** The household's IANA zone for Run times; undefined uses this device's. */
  zone: string | undefined;
  /** A Skip drawn without its revision's Steps, which it does not retain. */
  stepsOmitted: boolean;
  /** The node whose details are open; one at a time. */
  selected?: string;
  select: (id: string | undefined) => void;
}

/** Summary's folding, present only while Summary is drawn. */
interface FoldContext {
  /** Folds drawn open: the reader's, and those a Run keeps open. */
  open: ReadonlySet<string>;
  /** Folds that hold where a Run stopped or is; they cannot fold. */
  pinned: ReadonlySet<string>;
  /** Opens or folds one fold; `focus` names the node to focus after it redraws. */
  toggle: (id: string, open: boolean, focus?: string) => void;
  /** Where a failed or stopped Run stopped, whose unreached tail folds. */
  stop?: string;
  /** A Step's household name, for fold controls' names. */
  name: (id: string) => string;
}

interface GraphContext {
  refs: AutomationReferences;
  wording: AutomationGraphWording;
  triggers: readonly AutomationTrigger[];
  run?: RunContext;
  fold?: FoldContext;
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
                zone={run.zone}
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
      run.now,
      run.zone
    ),
    words: executionWords(
      ctx.refs,
      execution,
      run.snapshot,
      runStepOf(run),
      run.now,
      run.zone
    ),
    // A Wait's evidence already says how long it waited.
    times:
      execution.kind === "delay" || !execution.completed_at
        ? { started: execution.started_at }
        : { started: execution.started_at, completed: execution.completed_at },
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
  action,
}: {
  ctx: GraphContext;
  node: Extract<GraphNodeModel, { type: "step" }>;
  /** Summary's Collapse on the first Step of an opened group. */
  action?: ReactNode;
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
      action={action}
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

/**
 * A drawn sequence: its items, the width its widest fork asks for so a side
 * can make room for it, and its chain of one-sided checks (`graph-lanes.ts`).
 */
interface DrawnSequence {
  items: GraphSequenceItem[];
  width: number;
  chain: GraphChain;
}

/**
 * Items, their width and their chain. `level` is the lane level a one-sided
 * check directly in this sequence takes: 1 where a column starts.
 */
const sequenceItems = (
  ctx: GraphContext,
  sequence: GraphSequenceModel,
  level: number
): DrawnSequence => {
  if (ctx.fold) {
    return foldedItems(ctx, ctx.fold, sequence, level);
  }
  let width = graphSideWidth;
  const chains: GraphChain[] = [];
  const items = sequence.map((item): GraphSequenceItem => {
    const taken = ctx.run?.overlay.into.get(item.id) ?? "unknown";
    if (item.type !== "fork") {
      return {
        id: item.id,
        taken,
        content: <NodeView ctx={ctx} node={item} />,
      };
    }
    const { sides, chain, lane } = forkSides(ctx, item, level);
    // The side's own 12px padding on each side surrounds the inner fork.
    width = Math.max(width, graphForkWidth(sides) + 24);
    chains.push(chain);
    return {
      id: item.id,
      taken,
      content: <ForkView ctx={ctx} fork={item} sides={sides} lane={lane} />,
    };
  });
  return { items, width, chain: mergeChains(chains) };
};

const runState = (ctx: GraphContext, id: string) =>
  ctx.run?.overlay.nodes.get(id)?.state;
const reached = (ctx: GraphContext, id: string) => {
  const state = runState(ctx, id);
  return state !== undefined && state !== "not-reached" && state !== "upcoming";
};
const intoItem = (ctx: GraphContext, id: string) =>
  ctx.run?.overlay.into.get(id) ?? "unknown";
const firstNodeId = (item: FoldItem) =>
  item.type === "group" ? (item.members[0]?.id ?? item.id) : item.id;

/** A side's label as words alone, for a folded check's side lines. */
const sideLabelText = (ctx: GraphContext, side: GraphSide): string => {
  if (side.kind !== "branch") {
    const label = sideLabel(ctx, side);
    return typeof label === "string" ? label : "";
  }
  return ctx.wording === "plain"
    ? `${plainWording.ifBranch}${phraseText(
        conditionPhrase(ctx, side.condition, side.path),
        ctx.refs.entityLabel,
        ctx.refs.childName
      )}`
    : `Path ${side.index + 1}`;
};

/** "Yes: close Garage door, wait 30 seconds, then one more check (4 steps)" */
const foldedSideText = (ctx: GraphContext, side: GraphSide): string => {
  const label = sideLabelText(ctx, side);
  const summary = sideSummary(ctx.refs, side.sequence, ctx.wording === "plain");
  return summary
    ? `${label}: ${phraseText(summary, ctx.refs.entityLabel, ctx.refs.childName)}`
    : label;
};

/** A check drawn as one node: its text and one line per side. */
const FoldedCheckNode = ({
  ctx,
  fold,
  fork,
  check,
}: {
  ctx: GraphContext;
  fold: FoldContext;
  fork: GraphForkModel;
  check: Extract<GraphForkModel["check"], { type: "if" | "choose" }>;
}) => (
  <GraphNode
    kind="check"
    label={(ctx.wording === "plain" ? plainWording : exactWording).check}
    nodeId={fork.id}
    {...executionCard(
      ctx,
      fork.id,
      <StepCopy ctx={ctx.refs} step={check.step} path={check.path} />
    )}
    action={
      <FoldButton
        id={fork.id}
        open={false}
        name={fold.name(fork.id)}
        onToggle={() => fold.toggle(fork.id, true)}
      />
    }
    more={
      <FoldedSides
        sides={fork.sides.map((side) => ({
          id: side.id,
          text: foldedSideText(ctx, side),
          taken: ctx.run?.overlay.sides.get(side.id) ?? "unknown",
        }))}
      />
    }
  >
    {checkText(ctx, check)}
  </GraphNode>
);

/** One state for a group, when its members share it; else it would be open. */
const groupState = (ctx: GraphContext, group: ActionGroup) => {
  const states = new Set(
    group.members.map((member) => runState(ctx, member.id))
  );
  const [state] = states;
  return states.size === 1 && state ? state : undefined;
};

/** Like actions in a row drawn as one node: "Turn off 3 things". */
const FoldedGroupNode = ({
  ctx,
  fold,
  group,
}: {
  ctx: GraphContext;
  fold: FoldContext;
  group: ActionGroup;
}) => {
  const state = groupState(ctx, group);
  const text = groupPhrase(group);
  return (
    <GraphNode
      kind="action"
      label={plainKindLabel.command}
      nodeId={group.id}
      state={state && nodeStates[state]}
      outcome={state && outcomeName[state]}
      action={
        <FoldButton
          id={group.id}
          open={false}
          name={text}
          onToggle={() => fold.toggle(group.id, true)}
        />
      }
      more={
        <p
          data-slot="graph-node-members"
          className="text-caption text-gray-9 group-data-[state=not-reached]/node:text-muted-foreground m-0 mt-1.5"
        >
          {group.members
            .map(({ step }) =>
              step.kind === "command"
                ? (ctx.refs.entityLabel(step.entity_id) ?? step.entity_id)
                : step.id
            )
            .join(", ")}
        </p>
      }
    >
      {text}
    </GraphNode>
  );
};

/** What Summary draws for one item: a folded node, or the item opened. */
const foldedItem = (
  ctx: GraphContext,
  fold: FoldContext,
  item: FoldItem,
  level: number
): DrawnSequence => {
  const open = fold.open.has(item.id);
  const control = (name: string) =>
    fold.pinned.has(item.id) ? undefined : (
      <FoldButton
        id={item.id}
        open
        name={name}
        onToggle={() => fold.toggle(item.id, false)}
      />
    );
  if (item.type === "group") {
    if (!open) {
      return {
        items: [
          {
            id: item.id,
            taken: intoItem(ctx, firstNodeId(item)),
            content: <FoldedGroupNode ctx={ctx} fold={fold} group={item} />,
          },
        ],
        width: graphSideWidth,
        chain: noChain,
      };
    }
    return {
      items: item.members.map((member, index) => ({
        id: member.id,
        taken: intoItem(ctx, member.id),
        content: (
          <StepNode
            ctx={ctx}
            node={member}
            action={index === 0 ? control(groupPhrase(item)) : undefined}
          />
        ),
      })),
      width: graphSideWidth,
      chain: noChain,
    };
  }
  const taken = intoItem(ctx, item.id);
  if (item.type !== "fork") {
    return {
      items: [
        { id: item.id, taken, content: <NodeView ctx={ctx} node={item} /> },
      ],
      width: graphSideWidth,
      chain: noChain,
    };
  }
  const { check } = item;
  if (check.type !== "admission" && !open) {
    return {
      items: [
        {
          id: item.id,
          taken,
          content: (
            <FoldedCheckNode ctx={ctx} fold={fold} fork={item} check={check} />
          ),
        },
      ],
      width: graphSideWidth,
      chain: noChain,
    };
  }
  const { sides, chain, lane } = forkSides(ctx, item, level);
  return {
    items: [
      {
        id: item.id,
        taken,
        content: (
          <ForkView
            ctx={ctx}
            fork={item}
            sides={sides}
            lane={lane}
            action={
              check.type === "admission"
                ? undefined
                : control(fold.name(item.id))
            }
          />
        ),
      },
    ],
    // The side's own 12px padding on each side surrounds the inner fork.
    width: Math.max(graphSideWidth, graphForkWidth(sides) + 24),
    chain,
  };
};

/**
 * Summary's items: checks and groups folded unless open, and a stopped Run's
 * unreached tail folded into one quiet stub.
 */
const foldedItems = (
  ctx: GraphContext,
  fold: FoldContext,
  sequence: GraphSequenceModel,
  level: number
): DrawnSequence => {
  const all = groupActions(ctx.refs, sequence, ctx.wording === "plain");
  const tail = fold.stop
    ? unreachedTail(all, fold.stop, (id) => reached(ctx, id))
    : undefined;
  const hidden = tail ? all[tail.from] : undefined;
  const key = hidden && tailId(hidden);
  const folded = tail && hidden && key && !fold.open.has(key);
  const drawn = folded ? all.slice(0, tail.from) : all;
  let width = graphSideWidth;
  const chains: GraphChain[] = [];
  const items = drawn.flatMap((item) => {
    const one = foldedItem(ctx, fold, item, level);
    width = Math.max(width, one.width);
    chains.push(one.chain);
    return one.items;
  });
  if (folded) {
    items.push({
      id: key,
      taken: intoItem(ctx, firstNodeId(hidden)),
      content: (
        <GraphNode
          kind="data"
          state="not-reached"
          nodeId={key}
          action={
            <Button
              variant="outline"
              className="max-tablet:h-11"
              data-fold-control={key}
              onClick={() => fold.toggle(key, true, hidden.id)}
            >
              Show them
            </Button>
          }
        >
          Not reached:{" "}
          {tail.steps === 1 ? "1 more step" : `${tail.steps} more steps`}
        </GraphNode>
      ),
    });
  }
  return { items, width, chain: mergeChains(chains) };
};

/** A side that only stops: drawn as a stub, not a box. */
const onlyStops = (side: GraphSide) =>
  side.sequence.length > 0 &&
  side.sequence.every((item) => item.type === "stop");

/** Steps on the first side only, and a second side that carries on: what a lane can draw. */
const oneSided = ({ sides: [filled, empty, ...rest] }: GraphForkModel) =>
  filled !== undefined &&
  empty !== undefined &&
  rest.length === 0 &&
  filled.sequence.length > 0 &&
  !onlyStops(filled) &&
  sideRejoins(filled) &&
  empty.sequence.length === 0 &&
  sideRejoins(empty);

/**
 * A fork's sides, the chain it adds to its sequence, and its lane level when
 * it is a one-sided check within its column's cap. A lane check's Steps stay
 * in its column, one level deeper; every other side starts a column.
 */
const forkSides = (
  ctx: GraphContext,
  fork: GraphForkModel,
  level: number
): { sides: GraphForkSide[]; chain: GraphChain; lane: number | undefined } => {
  const lane = oneSided(fork) ? laneLevel(level) : undefined;
  let filledChain = noChain;
  const sides = fork.sides.map((side, index): GraphForkSide => {
    const label = sideLabel(ctx, side);
    const taken = ctx.run?.overlay.sides.get(side.id) ?? "unknown";
    if (onlyStops(side)) {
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
    const inColumn = lane !== undefined && index === 0;
    const { items, width, chain } = sequenceItems(
      ctx,
      side.sequence,
      inColumn ? lane + 1 : 1
    );
    if (index === 0) {
      filledChain = chain;
    }
    const column = inColumn ? undefined : columnLanes(chain);
    return {
      id: side.id,
      label,
      items,
      rejoins: sideRejoins(side),
      taken,
      exit: ctx.run?.overlay.exits.get(side.id),
      maxWidth: width,
      ...(column ? { column } : {}),
    };
  });
  return { sides, chain: graphForkChain(sides, filledChain), lane };
};

/** A branching Step's check, as its card words it. */
const checkText = (
  ctx: GraphContext,
  check: Extract<GraphForkModel["check"], { type: "if" | "choose" }>
): ReactNode => {
  if (ctx.wording !== "plain") {
    return <StepCopy ctx={ctx.refs} step={check.step} path={check.path} />;
  }
  return check.type === "if" ? (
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
};

const ForkView = ({
  ctx,
  fork,
  sides,
  lane,
  action,
}: {
  ctx: GraphContext;
  fork: GraphForkModel;
  sides: GraphForkSide[];
  /** The check's lane level in its column, when it is a one-sided check. */
  lane: number | undefined;
  /** Summary's Collapse on an expanded check. */
  action?: ReactNode;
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
      const run = executionCard(
        ctx,
        fork.id,
        <StepCopy ctx={ctx.refs} step={check.step} path={check.path} />
      );
      return (
        <GraphFork
          label={(plain ? plainWording : exactWording).check}
          {...run}
          action={action}
          check={checkText(ctx, check)}
          nodeId={fork.id}
          sides={sides}
          lane={lane}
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

/**
 * The sentence that sums up a drawn Run, a still placeholder while the
 * household's zone is unknown, or nothing for a plan.
 */
const RunSummaryLine = ({
  id,
  pending,
  sentence,
  deviceTime,
}: {
  id: string;
  pending: boolean;
  sentence: string | undefined;
  /** The household's zone could not be read, so times are this device's. */
  deviceTime: boolean;
}) => {
  if (pending) {
    return (
      <p
        data-slot="automation-graph-summary-pending"
        aria-busy="true"
        className="m-0 mb-4 h-5"
      >
        <span className="bg-gray-3 inline-block h-3.5 w-64 max-w-full rounded-xs" />
      </p>
    );
  }
  if (!sentence) {
    return null;
  }
  return (
    <p
      id={id}
      data-slot="automation-graph-summary"
      className="text-label text-gray-9 m-0 mb-4"
    >
      {sentence}
      {deviceTime && (
        <span className="text-caption text-muted-foreground block">
          {deviceTimeNote}
        </span>
      )}
    </p>
  );
};

/** Moves focus into the graph after it redraws: a fold control, else a node. */
const focusInGraph = (
  root: HTMLElement | null,
  target: { control?: string; node?: string },
  scroll = false
) => {
  const control =
    target.control &&
    root?.querySelector<HTMLElement>(
      `[data-fold-control="${CSS.escape(target.control)}"]`
    );
  const nodeId = target.node ?? target.control;
  const node =
    nodeId &&
    root?.querySelector<HTMLElement>(
      `[data-slot="graph-node"][data-node-id="${CSS.escape(nodeId)}"]`
    );
  const element =
    control ||
    (node &&
      (node.querySelector<HTMLElement>('[data-slot="graph-node-details"]') ??
        node));
  if (!element) {
    return;
  }
  if (element === node && !node.hasAttribute("tabindex")) {
    // An unreached node has no control; it takes focus only from here.
    node.tabIndex = -1;
  }
  if (scroll) {
    (node || element).scrollIntoView({
      block: "center",
      behavior: prefersReducedMotion() ? "auto" : "smooth",
    });
  }
  element.focus({ preventScroll: scroll });
};

const stuckStates = new Set<RunNodeState>(["failed", "running", "interrupted"]);

/** Where a Run stopped or is, for Jump; only a failed, stopped or running Run has one. */
const runPlace = (overlay: RunOverlay | undefined) => {
  if (overlay?.entry.kind !== "run") {
    return;
  }
  if (overlay.runningAt) {
    return { id: overlay.runningAt, label: "Jump to where it is" };
  }
  return overlay.stoppedAt
    ? { id: overlay.stoppedAt, label: "Jump to where it stopped" }
    : undefined;
};

interface FoldProps {
  /** Summary or All steps; uncontrolled by default. */
  detail?: GraphDetail;
  onDetailChange?: (detail: GraphDetail) => void;
  /** The checks, groups and unreached tails the reader opened in Summary. */
  openFolds?: ReadonlySet<string>;
  onOpenFoldsChange?: (open: ReadonlySet<string>) => void;
}

const useFoldState = (
  defaultDetail: GraphDetail,
  { detail, onDetailChange, openFolds, onOpenFoldsChange }: FoldProps
) => {
  const [ownDetail, setOwnDetail] = useState<GraphDetail>();
  const [ownOpen, setOwnOpen] = useState<ReadonlySet<string>>(new Set());
  return {
    detail: detail ?? ownDetail ?? defaultDetail,
    setDetail: (next: GraphDetail) => {
      setOwnDetail(next);
      onDetailChange?.(next);
    },
    open: openFolds ?? ownOpen,
    setOpen: (next: ReadonlySet<string>) => {
      setOwnOpen(next);
      onOpenFoldsChange?.(next);
    },
  };
};

const GraphBody = ({
  document,
  entityLabels,
  wording,
  labelledBy,
  historyEntry,
  stepsOmitted,
  folds,
}: {
  document: AutomationDocument;
  entityLabels?: ReadonlyMap<string, string>;
  wording: AutomationGraphWording;
  labelledBy: string;
  historyEntry?: AutomationHistoryEntry;
  stepsOmitted: boolean;
  folds: FoldProps;
}) => {
  const summaryId = useId();
  const [selected, setSelected] = useState<string>();
  const rootId = useId();
  // Where focus goes once a fold redraws; each request is a new object.
  const [focusRequest, setFocusRequest] = useState<{
    control?: string;
    node?: string;
  }>();
  const refs = useAutomationReferences(document, entityLabels);
  // "Today" for run times follows the cards' minute clock.
  const now = new Date(useMinuteClock());
  const graph = describeAutomationGraph(document.definition);
  const household = useHouseholdTime();
  // Until the household's zone is known, the Run waits rather than show the wrong times.
  const overlay =
    historyEntry && household.status !== "loading"
      ? describeRunOnGraph(graph, historyEntry)
      : undefined;
  const offers = offersSummary(graph);
  const state = useFoldState(offers ? "summary" : "every-step", folds);
  const plain = wording === "plain";
  const summary = state.detail === "summary";
  useEffect(() => {
    if (focusRequest) {
      focusInGraph(window.document.querySelector(`#${rootId}`), focusRequest);
    }
  }, [focusRequest, rootId]);
  // The folds that hold where the Run stopped or is stay open while it is drawn.
  const pinned =
    summary && overlay
      ? openingFor(
          refs,
          graph.sequence,
          new Set(
            [...overlay.nodes]
              .filter(([, node]) => stuckStates.has(node.state))
              .map(([id]) => id)
          ),
          plain
        )
      : new Set<string>();
  const name = stepName(
    { refs, wording, triggers: document.definition.triggers },
    document.definition
  );
  const fold: FoldContext | undefined = summary
    ? {
        open: new Set([...state.open, ...pinned]),
        pinned,
        toggle: (id, open, focus) => {
          const next = new Set(state.open);
          if (open) {
            next.add(id);
          } else {
            next.delete(id);
          }
          setFocusRequest(focus ? { node: focus } : { control: id });
          state.setOpen(next);
        },
        ...(overlay?.stoppedAt ? { stop: overlay.stoppedAt } : {}),
        name,
      }
    : undefined;
  const ctx: GraphContext = {
    refs,
    wording,
    triggers: document.definition.triggers,
    ...(fold ? { fold } : {}),
    ...(overlay
      ? {
          run: {
            overlay,
            snapshot: document.definition,
            now,
            zone: household.zone,
            stepsOmitted,
            ...(selected ? { selected } : {}),
            select: setSelected,
          },
        }
      : {}),
  };
  const { items, chain } = sequenceItems(ctx, graph.sequence, 1);
  const lanes = columnLanes(chain);
  const line = (
    <GraphSequence
      labelledBy={labelledBy}
      items={items}
      // Summary's main line has room to spare, so its cards wrap less.
      className={cn(
        summary &&
          "[&>li>[data-slot=graph-fork]>[data-slot=graph-node]]:max-w-[360px] [&>li>[data-slot=graph-node]]:max-w-[360px]"
      )}
    />
  );
  const place = runPlace(overlay);
  return (
    <div id={rootId} className="contents">
      {offers && (
        <FoldToolbar
          detail={state.detail}
          onDetailChange={(next) => state.setDetail(next)}
          {...(place
            ? {
                jump: {
                  label: place.label,
                  onJump: () =>
                    focusInGraph(
                      window.document.querySelector(`#${rootId}`),
                      { node: place.id },
                      true
                    ),
                },
              }
            : {})}
        />
      )}
      <RunSummaryLine
        id={summaryId}
        pending={Boolean(historyEntry) && !overlay}
        sentence={
          overlay &&
          runSummary({
            entry: overlay.entry,
            at: overlay.stoppedAt ?? overlay.runningAt,
            total: graphSteps(graph).length,
            stepName: stepName(ctx, document.definition),
            now,
            zone: household.zone,
          })
        }
        deviceTime={household.status === "fallback"}
      />
      {lanes ? <GraphColumn lanes={lanes}>{line}</GraphColumn> : line}
    </div>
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

interface AutomationGraphProps extends FoldProps {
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
 * Node and side ids follow `describeAutomationGraph`. A long plan opens in
 * Summary, which folds its checks and runs of like actions; the detail level
 * and the open folds are its own state unless the host controls them.
 */
export const AutomationGraph = ({
  document,
  wording = "plain",
  headingLevel = 3,
  entityLabels,
  historyEntry,
  documentRevision,
  className,
  ...folds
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
            folds={folds}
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
