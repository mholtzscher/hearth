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
  AutomationEnablementCard,
  AutomationManualRunCard,
} from "./automation-actions";
import AutomationStepTree, {
  AutomationConditionTree,
  AutomationVariables,
} from "./automation-step-tree";
import { AutomationTriggerList } from "./trigger-description";

const AutomationDefinitionSections = ({
  definition,
  labels,
  stepSummary,
}: {
  definition: AutomationDefinition;
  labels: ReadonlyMap<string, string>;
  stepSummary: ReturnType<typeof describeAutomationSteps>;
}) => (
  <>
    <Section title="Triggers">
      <AutomationTriggerList triggers={definition.triggers} labels={labels} />
    </Section>

    <Section title="Steps">
      <AutomationVariables
        variables={definition.variables}
        expressions={definition.variables_expr}
      />
      {stepSummary.functionCount > 0 && (
        <p className="text-muted-foreground text-label">
          Function Steps use the exact-JSON inspector in the stack builder.
          Untouched arguments and contract fingerprints are preserved.
        </p>
      )}
      {stepSummary.notificationCount > 0 && (
        <p className="text-muted-foreground text-label">
          Notification Steps are editable in the stack builder. Enablement
          changes preserve the complete definition.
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
  conflictNotice,
  editing,
  error,
  labels,
  loading,
  onEdit,
  onRun,
  onToggle,
  runError,
  runStarting,
  startedRun,
  toggleError,
  toggling,
}: {
  automation: Automation;
  conflictNotice: string | null;
  editing: boolean;
  error: Error | null;
  labels: ReadonlyMap<string, string>;
  loading: boolean;
  onEdit?: () => void;
  onRun: () => void;
  onToggle: (enabled: boolean) => void;
  runError: Error | null;
  runStarting: boolean;
  startedRun: AutomationRun | null;
  toggleError: Error | null;
  toggling: boolean;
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
      {!editing && authoringDocument && (
        <AutomationCard
          document={authoringDocument}
          automationId={automation.id}
          entityLabels={labels}
          headingLevel={2}
          onEdit={onEdit}
        />
      )}
      <div className="mt-3 grid gap-3 lg:grid-cols-2">
        <AutomationEnablementCard
          automation={automation}
          conflictNotice={conflictNotice}
          editing={editing}
          error={error}
          loading={loading}
          onToggle={onToggle}
          stepSummary={stepSummary}
          toggleError={toggleError}
          toggling={toggling}
        />
        <AutomationManualRunCard
          editing={editing}
          labels={labels}
          onRun={onRun}
          runError={runError}
          runStarting={runStarting}
          startedRun={startedRun}
        />
      </div>
      <AutomationDefinitionSections
        definition={definition}
        labels={labels}
        stepSummary={stepSummary}
      />
    </>
  );
};
