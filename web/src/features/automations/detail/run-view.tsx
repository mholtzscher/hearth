import type { ReactNode } from "react";

import { automationJsonText } from "../../../api/automation-json.ts";
import type { AutomationRun } from "../../../api/types.ts";
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from "../../../components/collapsible.tsx";
import { Facts } from "../../../components/facts.tsx";
import { RawJson } from "../../../components/raw-json.tsx";
import { StatusChip } from "../../../components/status-chip.tsx";
import { assertNever } from "../definition-tree";
import { valueFailureLabel } from "../run-evidence";
import AutomationStepTree, {
  AutomationConditionTree,
  AutomationVariables,
} from "./automation-step-tree";
import { StepExecutionTimeline } from "./execution-timeline";
import { causeRows, ConditionDecisionView } from "./run-cause";
import { AutomationTriggerList } from "./trigger-description";

const runOutcomeRows = (run: AutomationRun): [string, ReactNode][] => {
  switch (run.status) {
    case "running": {
      return [
        ["Completed at", "— (not complete yet)"],
        ["Failure", "—"],
      ];
    }
    case "succeeded": {
      return [
        ["Completed at", run.completed_at],
        ["Failure", "—"],
      ];
    }
    case "failed":
    case "interrupted": {
      return [
        ["Completed at", run.completed_at],
        ["Failure", run.failure_code],
      ];
    }
    default: {
      return assertNever(run);
    }
  }
};

const RunInitialization = ({ run }: { run: AutomationRun }) => {
  if (run.data_evidence === "legacy_unavailable") {
    return (
      <p>Value evidence unavailable (created before expression support).</p>
    );
  }
  const initialization = run.value_initialization;
  if (!initialization) {
    return <p>No initialization recorded yet.</p>;
  }
  return (
    <>
      <p>
        {initialization.kind} at {initialization.recorded_at}
      </p>
      {initialization.kind === "failed" && (
        <p>
          Initialization failure: {valueFailureLabel(initialization.failure)}
        </p>
      )}
      <Collapsible>
        <CollapsibleTrigger>Exact initialization JSON</CollapsibleTrigger>
        <CollapsiblePanel hiddenUntilFound keepMounted>
          <pre className="text-label max-h-96 overflow-auto font-mono break-all whitespace-pre-wrap">
            {automationJsonText(initialization)}
          </pre>
        </CollapsiblePanel>
      </Collapsible>
    </>
  );
};

/** One Run: header facts, Fact evidence, ordered Step executions, and the
    immutable definition snapshot the Run executed. */
export const AutomationRunView = ({
  run,
  labels,
}: {
  run: AutomationRun;
  labels: ReadonlyMap<string, string>;
}) => (
  <div>
    <div className="flex flex-wrap items-center gap-2">
      <StatusChip label="run" status={run.status} />
      <StatusChip label="cause" status={run.cause.kind} />
      <span className="text-muted-foreground text-label">
        revision {run.revision}
      </span>
    </div>
    <Facts
      rows={[
        ["Run id", run.id],
        ["Automation", run.automation_name],
        ["Started at", run.started_at],
        ...runOutcomeRows(run),
        [
          "Matched triggers",
          run.matched_trigger_ids.length > 0
            ? run.matched_trigger_ids.join(", ")
            : "none (a manual Run starts without one)",
        ],
      ]}
    />
    <div className="mt-2">
      <Facts rows={causeRows(run.cause, labels)} />
    </div>
    <ConditionDecisionView decision={run.condition_decision} />
    <h3 className="text-body mt-4 font-semibold">Run value initialization</h3>
    <RunInitialization run={run} />
    <h3 className="text-body mt-4 font-semibold">Step executions</h3>
    <p className="text-muted-foreground text-label">
      One zero-based sequence across all Step kinds. Only durably reached Steps
      appear; absence does not establish why a Step was not reached. Expected
      due times are diagnostic UTC timestamps, not countdowns or timer
      authority. Reserved Command, attempt and invocation IDs do not prove
      admission or dispatch. Missing external detail does not change retained
      outcomes.
    </p>
    <StepExecutionTimeline run={run} />
    <h3 className="text-body mt-4 font-semibold">Definition snapshot</h3>
    <AutomationTriggerList triggers={run.snapshot.triggers} labels={labels} />
    <AutomationVariables
      variables={run.snapshot.variables}
      expressions={run.snapshot.variables_expr}
    />
    {run.snapshot.conditions && (
      <AutomationConditionTree
        condition={run.snapshot.conditions}
        labels={labels}
      />
    )}
    <AutomationStepTree steps={run.snapshot.steps} labels={labels} />
    <RawJson value={run} code={automationJsonText(run)} title="Raw Run JSON" />
  </div>
);
