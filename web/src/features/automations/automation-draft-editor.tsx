import { Button } from "../../components/button";
import { Notice, StatusNotice } from "../../components/notice";
import { cn } from "../../lib/utils";
import { SaveDiagnostics } from "../workspace/save-diagnostics";
import { useWorkspace } from "../workspace/workspace";
import type { AutomationDraft, DocumentIssue } from "./document";
import { LazyAutomationFlow } from "./flow/lazy-automation-flow";

/**
 * Focus a Step's card on the canvas's flow, not a conversation preview's;
 * React Flow pans a focused card into view.
 */
const focusAutomationStep = (id: string) => {
  requestAnimationFrame(() => {
    const step = [
      ...document.querySelectorAll<HTMLElement>(
        '[data-slot="automation-flow-canvas"][data-variant="panel"] [data-automation-step-id]'
      ),
    ].find((element) => element.dataset.automationStepId === id);
    (step?.closest<HTMLElement>(".react-flow__node") ?? step)?.focus();
  });
};

const SaveErrorNotice = ({
  error,
  draft,
  saving,
  invalid,
}: {
  error: string;
  draft: AutomationDraft;
  saving: boolean;
  invalid: boolean;
}) => {
  const workspace = useWorkspace();
  return (
    <Notice role="alert">
      {error}
      {draft.base && (
        <Button
          className="m-1.5"
          variant="outline"
          size="touch"
          disabled={saving}
          onClick={() => workspace.reload()}
        >
          Reload saved version
        </Button>
      )}
      <Button
        className="m-1.5"
        variant="outline"
        size="touch"
        disabled={saving || invalid}
        onClick={() => workspace.save(true)}
      >
        Save as new
      </Button>
    </Notice>
  );
};

const InvalidNotice = ({ issues }: { issues: DocumentIssue[] }) => (
  <StatusNotice>
    Fix or discard invalid editor values before saving.
    {issues.map((issue) => (
      <p key={`${issue.path}:${issue.message}`}>
        {issue.path}: {issue.message}
      </p>
    ))}
  </StatusNotice>
);

/** The open Automation draft's state that its header and editor both read. */
export const useAutomationDraftState = () => {
  const workspace = useWorkspace();
  const draft = workspace.automationDraft;
  if (!draft) {
    throw new Error("Automation editor requires a draft");
  }
  return {
    workspace,
    draft,
    issues: workspace.automationIssues,
    invalid: !workspace.canSave,
    unsaved: workspace.unsaved,
    saving: workspace.saving,
  };
};

export const AutomationDraftEditor = ({
  settingsHost,
  toggling = false,
  className,
}: {
  settingsHost: HTMLElement | null;
  toggling?: boolean;
  className?: string;
}) => {
  const { workspace, draft, issues, invalid, saving } =
    useAutomationDraftState();
  return (
    <>
      {workspace.error && (
        <SaveErrorNotice
          error={workspace.error}
          draft={draft}
          saving={saving}
          invalid={invalid}
        />
      )}
      <SaveDiagnostics
        issues={workspace.diagnostics}
        onSelectStep={focusAutomationStep}
      />
      {invalid && <InvalidNotice issues={issues} />}
      <fieldset
        className={cn("m-0 min-w-0 border-0 p-0", className)}
        disabled={saving || toggling}
      >
        <LazyAutomationFlow
          settingsHost={settingsHost}
          key={`${workspace.editorEpoch}:${draft.origin_artifact_id ?? ""}`}
          document={draft.document}
          saved={draft.base ? draft.original : null}
          suggestionPast={draft.suggestionPast}
          onFocusTarget={workspace.handleFocusTarget}
          variant="panel"
          mode="edit"
          frozen={saving || toggling}
          headingLevel={2}
          onChange={(document) => workspace.editAutomation(document)}
          onValidityChange={(valid) => workspace.setEditorValid(valid)}
        />
      </fieldset>
    </>
  );
};
