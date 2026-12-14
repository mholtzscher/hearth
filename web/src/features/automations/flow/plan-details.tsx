import { formatJsonSource } from "../../../api/automation-json";
import type {
  AutomationBranchCondition,
  AutomationStep,
} from "../../../api/types";
import { EntityRef } from "../automation-read";
import type { ReadReferences } from "../automation-read";
import {
  automationDurationText,
  describeAutomationCondition,
} from "../definition-tree";
import { documentValue } from "../document";
import type { AutomationDocument } from "../document";
import { Disclosure } from "./flow-fields";
import type { FlowNodeData } from "./flow-model";
import { useFlowWords } from "./flow-parts";
import type { FlowWords } from "./flow-summaries";
import { summaryTitle } from "./panel-header";

const route = (steps: AutomationStep[] | undefined, words: FlowWords) => {
  if (!steps?.length) {
    return "Continue";
  }
  return steps.map((step) => {
    if (step.kind === "if" || step.kind === "choose") {
      return (
        <p key={step.id}>
          {step.kind === "if" && "Check: "}
          {summaryTitle(words.stepCard(step))}
        </p>
      );
    }
    return <p key={step.id}>{words.step(step)}</p>;
  });
};

const precision = (
  data: FlowNodeData,
  document: AutomationDocument,
  words: FlowWords,
  zone?: string
) => {
  const { definition } = document;
  switch (data.kind) {
    case "start": {
      return data.trigger?.kind === "cron" ? (
        <p>
          {zone
            ? `${zone.split("/").at(-1)?.replaceAll("_", " ")} time`
            : "Household time"}
        </p>
      ) : null;
    }
    case "admission": {
      return <p>If this check fails, skip {definition.name}.</p>;
    }
    case "check": {
      const { step, path } = data;
      if (step.kind === "if") {
        return (
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2">
            <dt className="font-medium">Yes</dt>
            <dd>{route(step.then, words)}</dd>
            <dt className="font-medium">No</dt>
            <dd>{route(step.else, words)}</dd>
          </dl>
        );
      }
      return (
        <ol className="list-none divide-y">
          {step.branches.map((branch, index) => (
            <li className="py-3 first:pt-0 last:pb-0" key={branch.id}>
              <p className="font-medium">
                {summaryTitle(
                  words.conditionCard(
                    branch.conditions,
                    [...path, "branches", index, "conditions"],
                    definition.triggers
                  )
                )}
              </p>
              <div className="text-muted-foreground mt-1">
                {route(branch.steps, words)}
              </div>
            </li>
          ))}
          <li className="pt-3">
            <p className="font-medium">Otherwise</p>
            <div className="text-muted-foreground mt-1">
              {route(step.default, words)}
            </div>
          </li>
        </ol>
      );
    }
    case "step": {
      const { step } = data;
      switch (step.kind) {
        case "command": {
          const entity = words.facts.entities.find(
            (item) => item.id === step.entity_id
          );
          const device = words.facts.devices.find(
            (item) => item.id === entity?.device_id
          );
          return device && device.name !== words.stepCard(step).subject ? (
            <p>Device: {device.name}</p>
          ) : null;
        }
        case "notification": {
          return (
            <p className="whitespace-pre-wrap">
              {step.title === undefined
                ? `Title from ${step.title_expr}`
                : `Title: ${step.title}`}
            </p>
          );
        }
        case "sub_automation": {
          return (
            <p>
              If {words.stepCard(step).subject} fails, {definition.name} stops
              here.
            </p>
          );
        }
        case "read_state": {
          return (
            <>
              {step.max_age_seconds !== undefined && (
                <p>
                  Use a reading at most{" "}
                  {automationDurationText(step.max_age_seconds * 1000)} old.
                </p>
              )}
              <p>
                {step.on_unusable === "null"
                  ? "If unavailable, continue without a reading."
                  : "If unavailable, stop the Run."}
              </p>
            </>
          );
        }
        case "function": {
          return <p>Adapter: {step.adapter_id}</p>;
        }
        default: {
          return null;
        }
      }
    }
    default: {
      return null;
    }
  }
};

const entityIds = (data: FlowNodeData) => {
  if (data.kind === "start" && data.trigger && "entity_id" in data.trigger) {
    return [data.trigger.entity_id];
  }
  if (data.kind === "step" && "entity_id" in data.step) {
    return [data.step.entity_id];
  }
  const ids = new Set<string>();
  const collect = (root: AutomationBranchCondition) => {
    for (const { condition } of describeAutomationCondition(root)) {
      if (condition.kind === "entity_state") {
        ids.add(condition.entity_id);
      }
    }
  };
  if (data.kind === "admission") {
    collect(data.condition);
  }
  if (data.kind === "check") {
    if (data.step.kind === "if") {
      collect(data.step.conditions);
    } else {
      for (const branch of data.step.branches) {
        collect(branch.conditions);
      }
    }
  }
  return [...ids];
};

export const ExactConfiguration = ({
  data,
  refs,
}: {
  data: FlowNodeData;
  refs: ReadReferences;
}) => {
  let path;
  if (data.kind === "start") {
    if (!data.trigger) {
      return <>No Triggers: started by hand or by another Automation</>;
    }
    path = [
      "triggers",
      data.definition.triggers.findIndex(
        (trigger) => trigger.id === data.trigger?.id
      ),
    ];
  } else if ("path" in data) {
    ({ path } = data);
  } else {
    return null;
  }
  return (
    <div className="text-caption text-muted-foreground grid min-w-0 grid-cols-1 gap-2 [overflow-wrap:anywhere]">
      {entityIds(data).map((id) => (
        <EntityRef key={id} ctx={refs} id={id} />
      ))}
      <pre className="font-mono whitespace-pre-wrap">
        {formatJsonSource(documentValue(refs.document, path))}
      </pre>
    </div>
  );
};
export const PlanDetails = ({
  data,
  document,
  refs,
  zone,
}: {
  data: FlowNodeData;
  document: AutomationDocument;
  refs: ReadReferences;
  zone?: string;
}) => {
  const words = useFlowWords();
  if (data.kind === "step" && data.step.kind === "delay") {
    return null;
  }
  if (data.kind === "start" && !data.trigger) {
    return null;
  }
  const detail = precision(data, document, words, zone);
  return (
    <div className="text-label mx-4 grid min-w-0 grid-cols-1 gap-2 border-t py-2 [overflow-wrap:anywhere]">
      {detail && <div className="grid gap-2 pt-1">{detail}</div>}
      <Disclosure label="Technical details">
        <ExactConfiguration data={data} refs={refs} />
      </Disclosure>
    </div>
  );
};
