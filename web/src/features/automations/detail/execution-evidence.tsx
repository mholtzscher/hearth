import { Link as RouterLink } from "react-router-dom";

import {
  automationJsonFieldText,
  automationJsonText,
} from "../../../api/automation-json";
import type {
  AutomationConditionEvaluation,
  AutomationDefinition,
  AutomationStepExecution,
} from "../../../api/types";
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from "../../../components/collapsible";
import { linkClass } from "../../../components/link-styles";
import { MonoId } from "../../../components/mono-id";
import { dateTimeReading } from "../date-time-wording";
import { assertNever, automationDurationText } from "../definition-tree";
import { developmentAutomationPath } from "../paths";
import { delayDueAt, snapshotStep } from "../run-evidence";

type ExecutionOf<Kind extends AutomationStepExecution["kind"]> = Extract<
  AutomationStepExecution,
  { kind: Kind }
>;

export const ConditionEvaluationView = ({
  evaluation,
}: {
  evaluation: AutomationConditionEvaluation;
}) => (
  <ul className="text-label">
    {evaluation.nodes.map((node) => {
      switch (node.kind) {
        case "date_time": {
          return (
            <li key={node.id}>
              {node.id}: {node.result} · {dateTimeReading(node)}
            </li>
          );
        }
        case "expression": {
          return (
            <li key={node.id}>
              {node.id}: {node.result} · expression value {String(node.value)}
            </li>
          );
        }
        case "trigger": {
          return (
            <li key={node.id}>
              {node.id}: {node.result} · matched triggers{" "}
              {node.matched_trigger_ids.join(", ") || "none"}
            </li>
          );
        }
        case "entity_state": {
          return (
            <li key={node.id}>
              {node.id}: {node.result}
              {node.result === "unknown" && <> · {node.unknown_reason}</>}
              {"selected_value" in node && (
                <>
                  {" "}
                  · selected value{" "}
                  {automationJsonFieldText(node, "selected_value")}
                </>
              )}
              {"observation_id" in node && (
                <>
                  {" "}
                  · observation {node.observation_id} at {node.observed_at}
                </>
              )}
            </li>
          );
        }
        default: {
          return assertNever(node);
        }
      }
    })}
  </ul>
);

const CommandExecutionEvidence = ({
  execution,
}: {
  execution: ExecutionOf<"command">;
}) => {
  const { evidence } = execution;
  return (
    <>
      <p>
        Command outcome:{" "}
        {evidence.command_outcome ?? "— (no confirmed Command outcome)"}
      </p>
      {evidence.verified_command_id && (
        <RouterLink
          className={linkClass}
          to={`/commands?command_id=${evidence.verified_command_id}`}
        >
          <MonoId value={evidence.verified_command_id} />
        </RouterLink>
      )}
      {evidence.command_id && (
        <p className="text-label font-mono break-all">
          Reserved Command: {evidence.command_id}
        </p>
      )}
      {evidence.correlation_id && (
        <p className="text-label font-mono break-all">
          Correlation: {evidence.correlation_id}
        </p>
      )}
      {!evidence.verified_command_id && (
        <p className="text-label">No ownership-verified Command link.</p>
      )}
      {evidence.reason_code && (
        <p className="text-label font-mono">{evidence.reason_code}</p>
      )}
    </>
  );
};

const DelayExecutionEvidence = ({
  execution,
  snapshot,
}: {
  execution: ExecutionOf<"delay">;
  snapshot: AutomationDefinition;
}) => {
  const step = snapshotStep(snapshot, execution.step_id);
  const duration = step?.kind === "delay" ? step.duration_ms : undefined;
  const due = delayDueAt(execution, step);
  return (
    <>
      {duration !== undefined && due !== undefined && (
        <>
          <p>Duration: {automationDurationText(duration)}</p>
          <p className="text-label font-mono">
            Expected due (diagnostic): {new Date(due).toISOString()}
          </p>
        </>
      )}
      <p className="text-label">No wait resumes after interruption.</p>
      {execution.evidence.reason_code && (
        <p className="text-label font-mono">{execution.evidence.reason_code}</p>
      )}
    </>
  );
};

const SubAutomationExecutionEvidence = ({
  execution,
  snapshot,
}: {
  execution: ExecutionOf<"sub_automation">;
  snapshot: AutomationDefinition;
}) => {
  const row = snapshotStep(snapshot, execution.step_id);
  const target = row?.kind === "sub_automation" ? row.automation_id : undefined;
  const { evidence } = execution;
  return (
    <>
      {"child_run_id" in evidence && (
        <p>
          Child Run:{" "}
          {target ? (
            <RouterLink
              className={linkClass}
              to={developmentAutomationPath(target, evidence.child_run_id)}
            >
              {evidence.child_run_id}
            </RouterLink>
          ) : (
            evidence.child_run_id
          )}
        </p>
      )}
      {"skip_id" in evidence && (
        <p>
          Condition Skip:{" "}
          {target ? (
            <RouterLink
              className={linkClass}
              to={developmentAutomationPath(target, evidence.skip_id)}
            >
              {evidence.skip_id}
            </RouterLink>
          ) : (
            evidence.skip_id
          )}
        </p>
      )}
      {"reason_code" in evidence && (
        <p className="text-label font-mono">{evidence.reason_code}</p>
      )}
      {"child_status" in evidence && (
        <p>
          Child outcome: {evidence.child_status} · {evidence.child_failure_code}
        </p>
      )}
    </>
  );
};

const NotificationExecutionEvidence = ({
  execution,
}: {
  execution: ExecutionOf<"notification">;
}) => {
  const { evidence } = execution;
  return (
    <>
      {evidence.attempt_id && (
        <RouterLink
          className={linkClass}
          to={`/notifications/${evidence.attempt_id}`}
        >
          {evidence.attempt_id}
        </RouterLink>
      )}
      <p>
        Provider outcome:{" "}
        {evidence.outcome ?? "— (no confirmed attempt outcome)"}
      </p>
      {evidence.outcome === "unknown" && (
        <p className="text-label">
          Submission may have occurred; acceptance is unproven. Do not
          automatically resend.
        </p>
      )}
      {evidence.outcome === "accepted" && (
        <p className="text-label">
          Provider acceptance, not recipient delivery.
        </p>
      )}
      {evidence.reason_code && (
        <p className="text-label font-mono">{evidence.reason_code}</p>
      )}
    </>
  );
};

const FunctionExecutionEvidence = ({
  execution,
}: {
  execution: ExecutionOf<"function">;
}) => {
  const { evidence } = execution;
  return (
    <>
      {evidence.invocation_id && (
        <p className="text-label font-mono break-all">
          Reserved invocation: {evidence.invocation_id}
        </p>
      )}
      <p>
        Invocation outcome:{" "}
        {evidence.invocation_outcome ?? "— (no terminal invocation evidence)"}
      </p>
      {evidence.catalog_revision && (
        <p className="text-label font-mono">
          Catalog revision: {evidence.catalog_revision}
        </p>
      )}
      {evidence.invocation_outcome === "unknown" && (
        <p className="text-label">
          Effects may have occurred; success is unproven. Do not automatically
          retry.
        </p>
      )}
      {evidence.reason_code && (
        <p className="text-label font-mono">{evidence.reason_code}</p>
      )}
    </>
  );
};

const BranchExecutionEvidence = ({
  execution,
}: {
  execution: ExecutionOf<"if" | "choose">;
}) => {
  const { evidence } = execution;
  return (
    <>
      <p>
        Selection:{" "}
        {evidence.outcome === "branch"
          ? `Alternative ${evidence.selected_branch_id}`
          : evidence.outcome}
      </p>
      <p className="text-label">
        Selection only; does not establish child completion.
      </p>
      {"failure_code" in evidence && (
        <p className="text-label font-mono">{evidence.failure_code}</p>
      )}
      <Collapsible>
        <CollapsibleTrigger>
          Evidence for {execution.step_id}
        </CollapsibleTrigger>
        <CollapsiblePanel hiddenUntilFound keepMounted>
          <pre className="text-label mt-2 overflow-auto font-mono whitespace-pre-wrap">
            {automationJsonText(execution)}
          </pre>
          {evidence.evaluations.map((item, index) => (
            <ConditionEvaluationView key={index} evaluation={item.evaluation} />
          ))}
        </CollapsiblePanel>
      </Collapsible>
    </>
  );
};

export const StepExecutionEvidence = ({
  execution,
  snapshot,
}: {
  execution: AutomationStepExecution;
  snapshot: AutomationDefinition;
}) => {
  switch (execution.kind) {
    case "command": {
      return <CommandExecutionEvidence execution={execution} />;
    }
    case "delay": {
      return (
        <DelayExecutionEvidence execution={execution} snapshot={snapshot} />
      );
    }
    case "sub_automation": {
      return (
        <SubAutomationExecutionEvidence
          execution={execution}
          snapshot={snapshot}
        />
      );
    }
    case "notification": {
      return <NotificationExecutionEvidence execution={execution} />;
    }
    case "function": {
      return <FunctionExecutionEvidence execution={execution} />;
    }
    case "if":
    case "choose": {
      return <BranchExecutionEvidence execution={execution} />;
    }
    case "read_state":
    case "set_variables": {
      return execution.phase === "succeeded" ? (
        <p>Value evidence recorded in execution.</p>
      ) : null;
    }
    default: {
      return assertNever(execution);
    }
  }
};
