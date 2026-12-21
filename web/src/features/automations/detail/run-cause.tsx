import type { ReactNode } from "react";
import { Link as RouterLink } from "react-router-dom";

import { automationJsonFieldText } from "../../../api/automation-json.ts";
import type {
  AutomationAdmissionCause,
  AutomationConditionDecision,
  AutomationDeviceFact,
} from "../../../api/types.ts";
import { linkClass } from "../../../components/link-styles.ts";
import { assertNever } from "../definition-tree";
import { developmentAutomationPath } from "../paths";
import { ConditionEvaluationView } from "./execution-evidence";
import { AutomationEntityLink } from "./trigger-description";

/** Retained Fact evidence rows, shared by a Run and a Skip. An Entity Event
    Fact reports its event name and carries no Observation value. */
const deviceFactRows = (
  fact: AutomationDeviceFact,
  labels: ReadonlyMap<string, string>
): [string, ReactNode][] => {
  const common: [string, ReactNode][] = [
    ["Fact id", fact.fact_id],
    ["Fact family", fact.family],
    [
      "Fact entity",
      <AutomationEntityLink
        key="Fact entity"
        entityId={fact.entity_id}
        labels={labels}
      />,
    ],
    ["Fact emitted", fact.emitted_at],
  ];
  switch (fact.family) {
    case "observation": {
      return [
        ...common,
        ["Observation id", fact.observation_id],
        ["Disposition", fact.disposition],
        ["Reported value", automationJsonFieldText(fact, "value")],
        [
          "Previous value",
          "previous_value" in fact
            ? automationJsonFieldText(fact, "previous_value")
            : "— (not reported)",
        ],
      ];
    }
    case "entity_event": {
      return [
        ...common,
        ["Event id", fact.event_id],
        ["Event name", fact.name],
        ["Reported value", "— (an Entity Event Fact carries no value)"],
      ];
    }
    default: {
      return assertNever(fact);
    }
  }
};

export const causeRows = (
  cause: AutomationAdmissionCause,
  labels: ReadonlyMap<string, string>
): [string, ReactNode][] => {
  switch (cause.kind) {
    case "manual": {
      return [["Admission cause", "manual"]];
    }
    case "invocation": {
      return [
        ["Admission cause", "invocation"],
        [
          "Parent Automation",
          <RouterLink
            key="Parent Automation"
            className={linkClass}
            to={developmentAutomationPath(cause.parent_automation_id)}
          >
            {cause.parent_automation_id}
          </RouterLink>,
        ],
        [
          "Parent Run",
          <RouterLink
            key="Parent Run"
            className={linkClass}
            to={developmentAutomationPath(
              cause.parent_automation_id,
              cause.parent_run_id
            )}
          >
            {cause.parent_run_id}
          </RouterLink>,
        ],
        ["Parent Step", cause.parent_step_id],
      ];
    }
    case "schedule": {
      return [["Admission cause", "schedule"]];
    }
    case "device_fact": {
      return deviceFactRows(cause.fact, labels);
    }
    case "sequence": {
      const { evidence } = cause;
      const rows: [string, ReactNode][] = [
        ["Sequence trigger", evidence.trigger_id],
      ];
      for (const [index, stage] of evidence.stages.entries()) {
        const label = `Stage ${index + 1}`;
        rows.push(
          [`${label} started`, stage.started_at],
          [`${label} due`, stage.due_at],
          [`${label} confirmed`, stage.confirmed_at]
        );
      }
      if (evidence.deadline) {
        rows.push(["Sequence deadline", evidence.deadline]);
      }
      return rows;
    }
    case "held_state": {
      return [
        ["Held trigger", cause.evidence.trigger_id],
        ["Hold started", cause.evidence.started_at],
        ["Hold due", cause.evidence.due_at],
      ];
    }
    default: {
      return assertNever(cause);
    }
  }
};

export const ConditionDecisionView = ({
  decision,
}: {
  decision: AutomationConditionDecision;
}) => {
  switch (decision.mode) {
    case "not_configured": {
      return <p>Admission Conditions not configured.</p>;
    }
    case "not_evaluated": {
      return <p>Admission Conditions not evaluated.</p>;
    }
    case "bypassed": {
      return <p>Admission Conditions bypassed.</p>;
    }
    case "evaluated": {
      return (
        <>
          <p>Admission Conditions: {decision.evaluation.result}</p>
          <ConditionEvaluationView evaluation={decision.evaluation} />
        </>
      );
    }
    default: {
      return assertNever(decision);
    }
  }
};
