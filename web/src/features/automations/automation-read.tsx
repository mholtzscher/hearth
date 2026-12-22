import { Fragment, useMemo } from "react";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";

import type { JsonPath } from "../../api/automation-json";
import type {
  AutomationBranchCondition,
  AutomationComparison,
  AutomationStep,
  AutomationTrigger,
} from "../../api/types";
import { Button } from "../../components/button";
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
  createCollapsibleController,
} from "../../components/collapsible";
import { cn } from "../../lib/utils";
import { ExpressionCode, JsonCode } from "./automation-code";
import { dateTimeSummary } from "./date-time-wording";
import { automationDurationText } from "./definition-tree";
import { documentValue } from "./document";
import type { AutomationDocument } from "./document";

const note = "block text-label text-muted-foreground";
const paragraph = "my-[5px] text-label text-muted-foreground";

/** A Step's kind in words; callers capitalize it with the `capitalize` utility. */
export const stepKindText = (kind: AutomationStep["kind"]) =>
  kind.replaceAll("_", " ");
/** Same-named Entities, such as several "Power" Entities, are told apart by their Device. */
export const entityLabelText = (name: string, device?: string) =>
  device ? `${device} (${name})` : name;

/** Display names for referenced resources; undefined while unknown, so the reference shows its ID. */
export interface ReadReferences {
  document: AutomationDocument;
  entityLabel: (id: string) => string | undefined;
  destinationName: (id: string) => string | undefined;
  childName: (id: string) => string | undefined;
  childMissing: (id: string) => boolean;
}
/** The read view also opens a referenced Automation's preview in place. */
export interface ReadContext extends ReadReferences {
  inspect: (id: string, button: HTMLButtonElement, reveal?: () => void) => void;
  reveal?: () => void;
}
/** Branch and Trigger wording shared by every read of a definition. */
export const readWording = {
  manualOnly: "Manual only · no automatic Triggers",
  thenSide: "Then · true",
  elseSide: "Else · false",
  noElse: "No Else; continue when false.",
  defaultSide: "Default",
  childMissing: "Automation not found. It may have been removed.",
} as const;
const operator: Record<string, string> = {
  eq: "equals",
  ne: "is not",
  lt: "is below",
  lte: "is at most",
  gt: "is above",
  gte: "is at least",
};
const exact = (ctx: ReadReferences, path: JsonPath) => (
  <JsonCode source={documentValue(ctx.document, path)} />
);
const join = (nodes: ReactNode[], separator: string) =>
  nodes.map((node, index) => (
    <Fragment key={index}>
      {index > 0 && separator}
      {node}
    </Fragment>
  ));

/** A reference to another resource inside read-view text. */
export const readLinkClass =
  "text-link focus-visible:outline-ring underline underline-offset-[3px] focus-visible:outline-2 focus-visible:outline-offset-3 focus-visible:outline-solid";
/** An Entity reads as its Device and name; the ID stays in the link's tooltip and target. */
export const EntityRef = ({ ctx, id }: { ctx: ReadReferences; id: string }) => (
  <Link
    className={readLinkClass}
    to={`/entities/${encodeURIComponent(id)}`}
    title={id}
  >
    {ctx.entityLabel(id) ?? id}
  </Link>
);
const Named = ({ id, name }: { id: string; name: string | undefined }) => (
  <span title={id}>{name ?? id}</span>
);
const comparisonText = (
  ctx: ReadReferences,
  value: AutomationComparison,
  path: JsonPath
): ReactNode => (
  <>
    {value.value_pointer || "value"} {operator[value.operator]}{" "}
    {exact(ctx, [...path, "operand"])}
  </>
);
export const ConditionText = ({
  ctx,
  condition,
  path,
}: {
  ctx: ReadReferences;
  condition: AutomationBranchCondition;
  path: JsonPath;
}): ReactNode => {
  switch (condition.kind) {
    case "date_time": {
      return dateTimeSummary(condition);
    }
    case "entity_state": {
      return (
        <>
          <EntityRef ctx={ctx} id={condition.entity_id} />{" "}
          {comparisonText(ctx, condition, path)}
          {condition.max_age_seconds === undefined
            ? ""
            : ` (max age ${condition.max_age_seconds} seconds)`}
        </>
      );
    }
    case "expression": {
      return <ExpressionCode source={condition.expr} />;
    }
    case "trigger": {
      return <>Trigger {condition.trigger_ids.join(", ")}</>;
    }
    case "not": {
      return condition.child.kind === "any" ? (
        <>
          None:{" "}
          {join(
            condition.child.children.map((child, index) => (
              <ConditionText
                key={child.id}
                ctx={ctx}
                condition={child}
                path={[...path, "child", "children", index]}
              />
            )),
            "; "
          )}
        </>
      ) : (
        <>
          Not (
          <ConditionText
            ctx={ctx}
            condition={condition.child}
            path={[...path, "child"]}
          />
          )
        </>
      );
    }
    case "all":
    case "any": {
      return (
        <>
          {condition.kind === "all" ? "All" : "Any"}:{" "}
          {join(
            condition.children.map((child, index) => (
              <ConditionText
                key={child.id}
                ctx={ctx}
                condition={child}
                path={[...path, "children", index]}
              />
            )),
            "; "
          )}
        </>
      );
    }
    default: {
      return null;
    }
  }
};
export const TriggerText = ({
  ctx,
  trigger,
  path,
}: {
  ctx: ReadReferences;
  trigger: AutomationTrigger;
  path: JsonPath;
}): ReactNode => {
  switch (trigger.kind) {
    case "cron": {
      return <>schedule {trigger.expression} (household timezone)</>;
    }
    case "entity_event": {
      return (
        <>
          <EntityRef ctx={ctx} id={trigger.entity_id} /> emits{" "}
          {trigger.event_name}
        </>
      );
    }
    case "sequence": {
      return (
        <>
          {join(
            trigger.stages.map((stage, index) => (
              <Fragment key={`${trigger.id}:${index}`}>
                <EntityRef ctx={ctx} id={stage.entity_id} />{" "}
                {join(
                  stage.comparisons.map((value, position) =>
                    comparisonText(ctx, value, [
                      ...path,
                      "stages",
                      index,
                      "comparisons",
                      position,
                    ])
                  ),
                  " and "
                )}{" "}
                for {automationDurationText(stage.for_seconds * 1000)}
              </Fragment>
            )),
            ", then "
          )}
          {trigger.stages.length > 1 &&
            trigger.within_seconds !== undefined &&
            ` (finish within ${automationDurationText(trigger.within_seconds * 1000)} after stage 1 is confirmed)`}
        </>
      );
    }
    case "observation": {
      const current =
        trigger.comparisons?.map((value, index) =>
          comparisonText(ctx, value, [...path, "comparisons", index])
        ) ?? [];
      const previous =
        trigger.previous_comparisons?.map((value, index) =>
          comparisonText(ctx, value, [...path, "previous_comparisons", index])
        ) ?? [];
      return (
        <>
          <EntityRef ctx={ctx} id={trigger.entity_id} /> has an{" "}
          {trigger.dispositions.join(" or ")} observation
          {current.length > 0 && <> where {join(current, " and ")}</>}
          {previous.length > 0 && <>; previous {join(previous, " and ")}</>}
        </>
      );
    }
    default: {
      return null;
    }
  }
};
const binding = (
  ctx: ReadReferences,
  path: JsonPath,
  literal: string,
  expression?: string
): ReactNode =>
  expression === undefined ? (
    exact(ctx, [...path, literal])
  ) : (
    <ExpressionCode source={expression} />
  );
const assignments = (
  ctx: ReadReferences,
  path: JsonPath,
  literals?: Record<string, unknown>,
  expressions?: Record<string, string>
): ReactNode =>
  join(
    [
      ...Object.keys(literals ?? {}).map((name) => (
        <>
          {name} = {exact(ctx, [...path, "assignments", name])}
        </>
      )),
      ...Object.entries(expressions ?? {}).map(([name, value]) => (
        <>
          {name} = <ExpressionCode source={value} />
        </>
      )),
    ],
    "; "
  );
const duration = (ms: number): string => {
  if (ms % 60_000 === 0) {
    return `${ms / 60_000} ${ms === 60_000 ? "minute" : "minutes"}`;
  }
  if (ms % 1000 === 0) {
    return `${ms / 1000} ${ms === 1000 ? "second" : "seconds"}`;
  }
  return `${ms} milliseconds`;
};
export const StepCopy = ({
  ctx,
  step,
  path,
}: {
  ctx: ReadReferences;
  step: AutomationStep;
  path: JsonPath;
}) => {
  switch (step.kind) {
    case "command": {
      return (
        <>
          {step.operation} <EntityRef ctx={ctx} id={step.entity_id} /> ·
          parameters {binding(ctx, path, "parameters", step.parameters_expr)}
        </>
      );
    }
    case "notification": {
      return (
        <>
          Notify{" "}
          <Named
            id={step.destination_id}
            name={ctx.destinationName(step.destination_id)}
          />{" "}
          · title {binding(ctx, path, "title", step.title_expr)} · message{" "}
          {binding(ctx, path, "message", step.message_expr)}
        </>
      );
    }
    case "delay": {
      return <>Wait {duration(step.duration_ms)}</>;
    }
    case "sub_automation": {
      return (
        <>
          Run{" "}
          <Named
            id={step.automation_id}
            name={ctx.childName(step.automation_id)}
          />
        </>
      );
    }
    case "if": {
      return (
        <>
          If{" "}
          <ConditionText
            ctx={ctx}
            condition={step.conditions}
            path={[...path, "conditions"]}
          />
        </>
      );
    }
    case "choose": {
      return <>Choose the first matching path</>;
    }
    case "function": {
      return (
        <>
          Call Function {step.adapter_id} / {step.function_key} · arguments{" "}
          {binding(ctx, path, "arguments", step.arguments_expr)}
        </>
      );
    }
    case "read_state": {
      return (
        <>
          Read State <EntityRef ctx={ctx} id={step.entity_id} /> ·{" "}
          {step.value_pointer || "root value"}
          {step.max_age_seconds === undefined
            ? ""
            : ` · max age ${step.max_age_seconds} seconds`}{" "}
          · on unusable: {step.on_unusable ?? "fail"}
        </>
      );
    }
    case "set_variables": {
      return (
        <>
          Set variables:{" "}
          {assignments(ctx, path, step.assignments, step.assignments_expr)}
        </>
      );
    }
    default: {
      return null;
    }
  }
};
/** Qualifying notes and actions follow the Step's own sentence. */
const StepAside = ({
  ctx,
  step,
}: {
  ctx: ReadContext;
  step: AutomationStep;
}) => {
  if (step.kind === "notification") {
    return (
      <small className={`${note} mt-0.5`}>
        Provider acceptance is not proof of delivery.
      </small>
    );
  }
  if (step.kind === "sub_automation") {
    return (
      <>
        <small className={`${note} mt-0.5`}>
          {ctx.childMissing(step.automation_id)
            ? readWording.childMissing
            : "Waits for child success."}
        </small>
        <Button
          variant="link"
          size="touch"
          className="text-violet-text p-0 text-left"
          aria-label={`Inspect child ${ctx.childName(step.automation_id) ?? step.automation_id}`}
          onClick={({ currentTarget }) => {
            if (currentTarget instanceof HTMLButtonElement) {
              ctx.inspect(step.automation_id, currentTarget, ctx.reveal);
            }
          }}
        >
          Inspect child
        </Button>
      </>
    );
  }
  return null;
};
const Branches = ({
  ctx,
  step,
  path,
  mode,
}: {
  ctx: ReadContext;
  step: AutomationStep;
  path: JsonPath;
  mode: "sentence" | "steps";
}) => {
  if (step.kind === "if") {
    return (
      <>
        <Arm
          ctx={ctx}
          title={readWording.thenSide}
          path={[...path, "then"]}
          steps={step.then}
          mode={mode}
        />
        {step.else ? (
          <Arm
            ctx={ctx}
            title={readWording.elseSide}
            path={[...path, "else"]}
            steps={step.else}
            mode={mode}
          />
        ) : (
          <p
            className={
              mode === "sentence"
                ? "text-body text-foreground m-0"
                : `${paragraph} max-tablet:ml-6 ml-7`
            }
          >
            {readWording.noElse}
          </p>
        )}
      </>
    );
  }
  if (step.kind === "choose") {
    return (
      <>
        {step.branches.map((branch, index) => (
          <Arm
            key={branch.id}
            ctx={ctx}
            title={`Path ${index + 1}`}
            condition={
              <ConditionText
                ctx={ctx}
                condition={branch.conditions}
                path={[...path, "branches", index, "conditions"]}
              />
            }
            path={[...path, "branches", index, "steps"]}
            steps={branch.steps}
            mode={mode}
          />
        ))}
        {step.default && (
          <Arm
            ctx={ctx}
            title={readWording.defaultSide}
            path={[...path, "default"]}
            steps={step.default}
            mode={mode}
          />
        )}
      </>
    );
  }
  return null;
};
const Arm = ({
  ctx,
  title,
  condition,
  steps,
  path,
  mode,
}: {
  ctx: ReadContext;
  title: string;
  condition?: ReactNode;
  steps: AutomationStep[];
  path: JsonPath;
  mode: "sentence" | "steps";
}) => {
  const controller = useMemo(() => createCollapsibleController(), []);
  const branch = {
    ...ctx,
    reveal: () => {
      ctx.reveal?.();
      controller.open();
    },
  };
  const Sequence = mode === "sentence" ? SentenceSequence : StackSequence;
  return (
    <Collapsible
      className="border-gray-5 max-tablet:pl-[9px] max-tablet:group-data-[stack=true]/sequence:ml-6 my-2 min-w-0 border-l pl-3 group-data-[stack=true]/sequence:ml-7"
      controller={controller}
      defaultOpen
    >
      <div className="flex flex-wrap items-baseline gap-x-2">
        <CollapsibleTrigger
          className={cn(
            "marker:text-gray-7 min-h-9 py-2",
            condition && "w-fit"
          )}
        >
          {title}{" "}
          <small className="text-label text-muted-foreground">
            · {steps.length} {steps.length === 1 ? "Step" : "Steps"}
          </small>
        </CollapsibleTrigger>
        {condition && <span className="min-w-0">{condition}</span>}
      </div>
      <CollapsiblePanel hiddenUntilFound keepMounted>
        <Sequence ctx={branch} steps={steps} path={path} />
      </CollapsiblePanel>
    </Collapsible>
  );
};
/** Prose is an outline of sentences; branches remain explicitly owned paths. */
export const SentenceSequence = ({
  ctx,
  steps,
  path,
}: {
  ctx: ReadContext;
  steps: AutomationStep[];
  path: JsonPath;
}) => (
  <div aria-label="Sentence sequence">
    {steps.map((step, index) => (
      <div className="py-2" key={step.id}>
        <p className="text-body text-foreground m-0">
          <StepCopy ctx={ctx} step={step} path={[...path, index]} />
          {step.kind !== "sub_automation" &&
          step.kind !== "if" &&
          step.kind !== "choose"
            ? "."
            : ""}
        </p>
        <StepAside ctx={ctx} step={step} />
        <Branches
          ctx={ctx}
          step={step}
          path={[...path, index]}
          mode="sentence"
        />
      </div>
    ))}
  </div>
);
/** Numbering restarts inside each owned sequence. */
export const StackSequence = ({
  ctx,
  steps,
  path,
}: {
  ctx: ReadContext;
  steps: AutomationStep[];
  path: JsonPath;
}) => (
  <ol className="m-0 list-none p-0" aria-label="Step stack sequence">
    {steps.map((step, index) => (
      <li
        key={step.id}
        data-stack="true"
        className="group/sequence not-first:border-border min-w-0 py-2.5 not-first:border-t"
      >
        <div className="max-tablet:grid-cols-[14px_minmax(0,1fr)] grid grid-cols-[18px_minmax(0,1fr)] items-start gap-x-2.5">
          <span
            className="text-label text-muted-foreground text-right"
            aria-hidden="true"
          >
            {index + 1}
          </span>
          <div>
            <span className={note}>
              <span className="capitalize">{stepKindText(step.kind)}</span> ·{" "}
              <code className="text-label">{step.id}</code>
            </span>
            <div className="text-label mt-0.5">
              <StepCopy ctx={ctx} step={step} path={[...path, index]} />
            </div>
            <StepAside ctx={ctx} step={step} />
          </div>
        </div>
        <Branches ctx={ctx} step={step} path={[...path, index]} mode="steps" />
      </li>
    ))}
  </ol>
);
export const InitialVariables = ({ ctx }: { ctx: ReadReferences }) => {
  const { definition } = ctx.document;
  if (!definition.variables && !definition.variables_expr) {
    return null;
  }
  return (
    <p className={paragraph}>
      Initial variables:{" "}
      {join(
        [
          ...Object.keys(definition.variables ?? {}).map((name) => (
            <>
              {name} = {exact(ctx, ["variables", name])}
            </>
          )),
          ...Object.entries(definition.variables_expr ?? {}).map(
            ([name, source]) => (
              <>
                {name} = <ExpressionCode source={source} />
              </>
            )
          ),
        ],
        "; "
      )}
    </p>
  );
};
