import { useMemo } from "react";

import type {
  Automation,
  AutomationDefinition,
  AutomationRun,
} from "../../../api/types.ts";
import { Section } from "../../../components/section.tsx";
import { AutomationCard } from "../automation-card";
import { describeAutomationSteps } from "../definition-tree";
import { fromSavedAutomation } from "../document";
import {
  AutomationFactsCard,
  AutomationManualRunCard,
} from "./automation-actions";
import AutomationStepTree, {
  AutomationConditionTree,
  AutomationVariables,
} from "./automation-step-tree";
import { AutomationTriggerList } from "./trigger-description";

const AutomationDefinitionSections = ({
  definition,
  statuses,
  labels,
  stepSummary,
}: {
  definition: AutomationDefinition;
  statuses: Automation["sequence_statuses"];
  labels: ReadonlyMap<string, string>;
  stepSummary: ReturnType<typeof describeAutomationSteps>;
}) => (
  <>
    <Section title="Triggers">
      <AutomationTriggerList
        triggers={definition.triggers}
        labels={labels}
        statuses={definition.enabled ? statuses : undefined}
      />
    </Section>

    <Section title="Steps">
      <AutomationVariables
        variables={definition.variables}
        expressions={definition.variables_expr}
      />
      {stepSummary.functionCount > 0 && (
        <p className="text-muted-foreground text-label">
          Function Steps use the exact-JSON inspector in Automations. Untouched
          arguments and contract fingerprints are preserved.
        </p>
      )}
      {stepSummary.notificationCount > 0 && (
        <p className="text-muted-foreground text-label">
          Edit Notification Steps in Automations.
        </p>
      )}
      {definition.conditions && (
        <>
          <h3 className="text-body font-semibold">Admission Conditions</h3>
          <AutomationConditionTree
            condition={definition.conditions}
            labels={labels}
          />
        </>
      )}
      <AutomationStepTree steps={definition.steps} labels={labels} />
    </Section>
  </>
);

export const AutomationDefinitionView = ({
  automation,
  labels,
  onRun,
  runError,
  runStarting,
  startedRun,
}: {
  automation: Automation;
  labels: ReadonlyMap<string, string>;
  onRun: () => void;
  runError: Error | null;
  runStarting: boolean;
  startedRun: AutomationRun | null;
}) => {
  const { definition } = automation;
  const stepSummary = describeAutomationSteps(definition.steps);
  const authoringDocument = useMemo(() => {
    try {
      return fromSavedAutomation(automation).document;
    } catch {
      return null;
    }
  }, [automation]);

  return (
    <>
      {authoringDocument && (
        <AutomationCard
          document={authoringDocument}
          automationId={automation.id}
          entityLabels={labels}
          headingLevel={2}
        />
      )}
      <div className="mt-3 grid gap-3 lg:grid-cols-2">
        <AutomationFactsCard
          automation={automation}
          stepSummary={stepSummary}
        />
        <AutomationManualRunCard
          labels={labels}
          onRun={onRun}
          runError={runError}
          runStarting={runStarting}
          startedRun={startedRun}
        />
      </div>
      <AutomationDefinitionSections
        definition={definition}
        statuses={automation.sequence_statuses}
        labels={labels}
        stepSummary={stepSummary}
      />
    </>
  );
};
