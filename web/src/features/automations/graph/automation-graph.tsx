import { useId } from "react";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";

import type { JsonPath } from "../../../api/automation-json";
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
import type { ReadReferences } from "../automation-read";
import { useAutomationReferences } from "../automation-references";
import { assertNever } from "../definition-tree";
import { readAutomationDocument } from "../document";
import type { AutomationDocument } from "../document";
import { GraphFork } from "./graph-fork";
import type { GraphForkSide } from "./graph-fork";
import { describeAutomationGraph, sideRejoins } from "./graph-model";
import type {
  GraphFork as GraphForkModel,
  GraphItem,
  GraphLinearStep,
  GraphNode as GraphNodeModel,
  GraphSide,
} from "./graph-model";
import { GraphNode } from "./graph-node";
import type { GraphNodeKind } from "./graph-node";
import { GraphSequence } from "./graph-sequence";
import type { GraphSequenceItem } from "./graph-sequence";

/** Words the read view has no counterpart for: the check label, the gate's sides and the ends. */
const graphWording = {
  noDefault: "No Default; continue when nothing matches.",
  check: "Check",
  pass: "True",
  skip: "False or unknown",
  stop: "Skip",
  stopText: "No Run starts.",
  end: "End",
} as const;

const stepKind: Record<GraphLinearStep["kind"], GraphNodeKind> = {
  command: "action",
  function: "action",
  delay: "wait",
  notification: "message",
  sub_automation: "automation",
  set_variables: "data",
  read_state: "data",
};

const StepText = ({
  ctx,
  step,
  path,
}: {
  ctx: ReadReferences;
  step: GraphLinearStep;
  path: JsonPath;
}) => {
  if (step.kind !== "sub_automation") {
    return <StepCopy ctx={ctx} step={step} path={path} />;
  }
  return (
    <>
      Run{" "}
      <Link
        className={readLinkClass}
        to={`/automations/${encodeURIComponent(step.automation_id)}`}
        title={step.automation_id}
      >
        {ctx.childName(step.automation_id) ?? step.automation_id}
      </Link>
      {ctx.childMissing(step.automation_id) && (
        <span className="text-muted-foreground block">
          {readWording.childMissing}
        </span>
      )}
    </>
  );
};

const NodeView = ({
  ctx,
  node,
}: {
  ctx: ReadReferences;
  node: GraphNodeModel;
}) => {
  switch (node.type) {
    case "start": {
      return (
        <GraphNode kind="start" label="When" nodeId={node.id}>
          {node.triggers.length > 0 ? (
            <ul className="m-0 list-none p-0">
              {node.triggers.map(({ trigger, path }, index) => (
                <li key={trigger.id}>
                  {index > 0 && "Or "}
                  <TriggerText ctx={ctx} trigger={trigger} path={path} /> ·
                  Trigger {trigger.id}
                </li>
              ))}
            </ul>
          ) : (
            readWording.manualOnly
          )}
          <InitialVariables ctx={ctx} />
        </GraphNode>
      );
    }
    case "step": {
      return (
        <GraphNode
          kind={stepKind[node.step.kind]}
          label={
            <span className="capitalize">{stepKindText(node.step.kind)}</span>
          }
          nodeId={node.id}
        >
          <StepText ctx={ctx} step={node.step} path={node.path} />
        </GraphNode>
      );
    }
    case "stop": {
      return (
        <GraphNode kind="stop" label={graphWording.stop} nodeId={node.id}>
          {graphWording.stopText}
        </GraphNode>
      );
    }
    case "end": {
      return (
        <GraphNode kind="end" nodeId={node.id}>
          {graphWording.end}
        </GraphNode>
      );
    }
    default: {
      return assertNever(node);
    }
  }
};

const sideLabel = (ctx: ReadReferences, side: GraphSide): ReactNode => {
  const empty = side.sequence.length === 0;
  switch (side.kind) {
    case "then": {
      return readWording.thenSide;
    }
    case "else": {
      return empty ? readWording.noElse : readWording.elseSide;
    }
    case "branch": {
      return (
        <ChoosePathTitle
          ctx={ctx}
          index={side.index}
          condition={side.condition}
          path={side.path}
        />
      );
    }
    case "default": {
      return empty ? graphWording.noDefault : readWording.defaultSide;
    }
    case "pass": {
      return graphWording.pass;
    }
    case "skip": {
      return graphWording.skip;
    }
    default: {
      return assertNever(side);
    }
  }
};

const ForkView = ({
  ctx,
  fork,
}: {
  ctx: ReadReferences;
  fork: GraphForkModel;
}) => {
  const sides: GraphForkSide[] = fork.sides.map((side) => ({
    id: side.id,
    label: sideLabel(ctx, side),
    rejoins: sideRejoins(side),
    items: side.sequence.map((item) => sequenceItem(ctx, item)),
  }));
  const { check } = fork;
  switch (check.type) {
    case "admission": {
      return (
        <GraphFork
          label="Only if"
          check={
            <ConditionText
              ctx={ctx}
              condition={check.condition}
              path={check.path}
            />
          }
          nodeId={fork.id}
          sides={sides}
        />
      );
    }
    case "if":
    case "choose": {
      return (
        <GraphFork
          label={graphWording.check}
          check={<StepCopy ctx={ctx} step={check.step} path={check.path} />}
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

const sequenceItem = (
  ctx: ReadReferences,
  item: GraphItem
): GraphSequenceItem => ({
  id: item.id,
  content:
    item.type === "fork" ? (
      <ForkView ctx={ctx} fork={item} />
    ) : (
      <NodeView ctx={ctx} node={item} />
    ),
});

const GraphBody = ({
  document,
  entityLabels,
  labelledBy,
}: {
  document: AutomationDocument;
  entityLabels?: ReadonlyMap<string, string>;
  labelledBy: string;
}) => {
  const ctx = useAutomationReferences(document, entityLabels);
  const graph = describeAutomationGraph(document.definition);
  return (
    <GraphSequence
      labelledBy={labelledBy}
      items={graph.sequence.map((item) => sequenceItem(ctx, item))}
    />
  );
};

interface AutomationGraphProps {
  /** The definition, with the exact source its literal values are shown from. */
  document: AutomationDocument;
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
