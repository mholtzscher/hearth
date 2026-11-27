import { useId } from "react";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";

import type { JsonPath } from "../../../api/automation-json";
import type { AutomationTrigger } from "../../../api/types";
import { cn } from "../../../lib/utils";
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
import { plainCondition, plainStep, plainTrigger } from "../plain-wording";
import type { Phrase } from "../plain-wording";
import { GraphFork, graphForkWidth, graphSideWidth } from "./graph-fork";
import type { GraphForkSide } from "./graph-fork";
import { describeAutomationGraph, sideRejoins } from "./graph-model";
import type {
  GraphFork as GraphForkModel,
  GraphLinearStep,
  GraphNode as GraphNodeModel,
  GraphSequence as GraphSequenceModel,
  GraphSide,
} from "./graph-model";
import { GraphNode } from "./graph-node";
import type { GraphNodeKind } from "./graph-node";
import { GraphSequence } from "./graph-sequence";
import type { GraphSequenceItem } from "./graph-sequence";
import { PlainPhrase } from "./plain-phrase";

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

interface GraphContext {
  refs: AutomationReferences;
  wording: AutomationGraphWording;
  triggers: readonly AutomationTrigger[];
}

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
  return (
    <GraphNode
      kind={kind}
      label={
        plainLabel ?? (
          <span className="capitalize">{stepKindText(step.kind)}</span>
        )
      }
      nodeId={node.id}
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

const NodeView = ({
  ctx,
  node,
}: {
  ctx: GraphContext;
  node: GraphNodeModel;
}) => {
  const plain = ctx.wording === "plain";
  switch (node.type) {
    case "start": {
      return (
        <GraphNode kind="start" label="When" nodeId={node.id}>
          {node.triggers.length > 0 ? (
            <ul className="m-0 list-none p-0">
              {node.triggers.map(({ trigger, path }, index) => (
                <li key={trigger.id}>
                  <TriggerLine
                    ctx={ctx}
                    trigger={trigger}
                    path={path}
                    index={index}
                  />
                </li>
              ))}
            </ul>
          ) : (
            (plain ? plainWording : readWording).manualOnly
          )}
          <InitialVariables ctx={ctx.refs} />
        </GraphNode>
      );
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
      return (
        <GraphNode kind="end" nodeId={node.id}>
          {(plain ? plainWording : exactWording).end}
        </GraphNode>
      );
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
    if (item.type !== "fork") {
      return { id: item.id, content: <NodeView ctx={ctx} node={item} /> };
    }
    const sides = forkSides(ctx, item);
    // The side's own 12px padding on each side surrounds the inner fork.
    width = Math.max(width, graphForkWidth(sides) + 24);
    return {
      id: item.id,
      content: <ForkView ctx={ctx} fork={item} sides={sides} />,
    };
  });
  return { items, width };
};

const forkSides = (ctx: GraphContext, fork: GraphForkModel): GraphForkSide[] =>
  fork.sides.map((side) => {
    const label = sideLabel(ctx, side);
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
        endNodeId: side.sequence[0]?.id,
      };
    }
    const { items, width } = sequenceItems(ctx, side.sequence);
    return {
      id: side.id,
      label,
      items,
      rejoins: sideRejoins(side),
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
      return (
        <GraphFork
          label="Only if"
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
      return (
        <GraphFork
          label={(plain ? plainWording : exactWording).check}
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

const GraphBody = ({
  document,
  entityLabels,
  wording,
  labelledBy,
}: {
  document: AutomationDocument;
  entityLabels?: ReadonlyMap<string, string>;
  wording: AutomationGraphWording;
  labelledBy: string;
}) => {
  const refs = useAutomationReferences(document, entityLabels);
  const graph = describeAutomationGraph(document.definition);
  const { items } = sequenceItems(
    { refs, wording, triggers: document.definition.triggers },
    graph.sequence
  );
  return <GraphSequence labelledBy={labelledBy} items={items} />;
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
  className,
}: AutomationGraphProps) => {
  const headingId = useId();
  const Heading = `h${headingLevel}` as const;
  let valid: AutomationDocument | undefined;
  let message = "Invalid definition";
  try {
    valid = readAutomationDocument(document.source);
  } catch (error) {
    if (error instanceof Error) {
      ({ message } = error);
    }
  }
  return (
    <section
      aria-labelledby={valid ? headingId : undefined}
      aria-label={valid ? undefined : "Automation graph"}
      data-slot="automation-graph"
      data-wording={wording}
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
