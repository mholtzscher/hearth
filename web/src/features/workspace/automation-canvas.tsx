import { Maximize2Icon, Minimize2Icon, XIcon } from "lucide-react";
import { useState } from "react";
import type { ReactNode, RefObject } from "react";

import { Button } from "../../components/button";
import { Notice, StatusNotice } from "../../components/notice";
import { pageHeadingClass } from "../../components/page-header";
import { cn } from "../../lib/utils";
import type { AutomationDraft, DocumentIssue } from "../automations/document";
import { LazyAutomationFlow } from "../automations/flow/lazy-automation-flow";
import {
  canvasHeader,
  canvasInner,
  canvasSubtitle,
  canvasTitle,
  canvasToolbar,
  canvasToolbarGroup,
  canvasWindowActions,
  phoneSaveBar,
  phoneSaveInset,
} from "./canvas-styles";
import { SaveDiagnostics } from "./save-diagnostics";
import { useWorkspace } from "./workspace";

export const saveButtonLabel = (
  saving: boolean,
  enabled: boolean,
  hasBase: boolean
) => {
  if (saving) {
    return "Saving…";
  }
  if (enabled) {
    return "Save and enable";
  }
  if (hasBase) {
    return "Save changes";
  }
  return "Save Automation";
};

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

const CanvasTitle = ({
  draft,
  unsaved,
}: {
  draft: AutomationDraft;
  unsaved: boolean;
}) => (
  <div className={canvasTitle}>
    <h2 className={pageHeadingClass}>{draft.document.definition.name}</h2>
    <p className={canvasSubtitle}>
      {draft.base
        ? `Automation · revision ${draft.base.revision}`
        : "New Automation"}{" "}
      <span className={unsaved ? "text-violet-text" : ""}>
        {unsaved ? "· Unsaved changes" : "· Saved"}
      </span>
    </p>
  </div>
);

const CanvasPrimaryActions = ({
  editor,
  setEditor,
  setExpanded,
  saving,
  invalid,
}: {
  editor: boolean;
  setEditor: (value: boolean) => void;
  setExpanded: (value: boolean) => void;
  saving: boolean;
  invalid: boolean;
}) => {
  const workspace = useWorkspace();
  return (
    <div className={canvasToolbarGroup}>
      <Button
        className="aria-expanded:bg-card aria-expanded:hover:bg-gray-3"
        variant="outline"
        size="touch"
        disabled={saving || !workspace.editorValid}
        aria-expanded={editor}
        onClick={() => setEditor(!editor)}
      >
        {editor ? "Done editing" : "Edit"}
      </Button>
      <Button
        variant="outline"
        size="touch"
        disabled={saving || invalid}
        onClick={() => {
          setExpanded(false);
          workspace.customize();
        }}
      >
        Ask Hearth to change
      </Button>
    </div>
  );
};

const CanvasSaveActions = ({
  draft,
  saving,
  unsaved,
  invalid,
}: {
  draft: AutomationDraft;
  saving: boolean;
  unsaved: boolean;
  invalid: boolean;
}) => {
  const workspace = useWorkspace();
  return (
    <div
      className={cn(canvasToolbarGroup, (unsaved || invalid) && phoneSaveBar)}
    >
      {(unsaved || invalid) && (
        <Button
          className="max-tablet:min-w-0 max-tablet:shrink max-tablet:whitespace-normal max-tablet:leading-[1.25]"
          variant="outline"
          size="touch"
          disabled={saving}
          onClick={() => workspace.discard()}
        >
          Discard changes
        </Button>
      )}
      {draft.base && (
        <Button
          className="max-tablet:min-w-0 max-tablet:shrink max-tablet:whitespace-normal max-tablet:leading-[1.25]"
          variant="outline"
          size="touch"
          disabled={saving || invalid}
          onClick={() => workspace.save(true)}
        >
          Save as new
        </Button>
      )}
      <Button
        className={cn(
          "max-tablet:min-w-0 max-tablet:shrink max-tablet:whitespace-normal max-tablet:leading-[1.25]",
          !(unsaved || invalid) && "max-tablet:hidden"
        )}
        size="touch"
        disabled={saving || invalid || !unsaved}
        onClick={() => workspace.save()}
      >
        {saveButtonLabel(
          saving,
          draft.document.definition.enabled,
          !!draft.base
        )}
      </Button>
    </div>
  );
};

const CanvasWindowActions = ({
  settings,
  expanded,
  setExpanded,
  expandButton,
  onClose,
  saving,
}: {
  expanded: boolean;
  setExpanded: (value: boolean) => void;
  settings: ReactNode;
  expandButton: RefObject<HTMLButtonElement | null>;
  onClose?: () => void;
  saving: boolean;
}) => (
  <div className={canvasWindowActions}>
    {settings}
    <Button
      ref={expandButton}
      variant="ghost"
      size="icon-touch"
      className={cn(
        "aria-expanded:text-muted-foreground aria-expanded:hover:bg-muted aria-expanded:bg-transparent",
        !expanded && "max-tablet:hidden"
      )}
      aria-label={expanded ? "Close expanded canvas" : "Expand"}
      aria-expanded={expanded}
      onClick={() => setExpanded(!expanded)}
    >
      {expanded ? (
        <Minimize2Icon aria-hidden="true" />
      ) : (
        <Maximize2Icon aria-hidden="true" />
      )}
    </Button>
    {onClose && (
      <Button
        disabled={saving}
        variant="ghost"
        size="icon-touch"
        aria-label="Close Automation"
        onClick={() => onClose()}
      >
        <XIcon aria-hidden="true" />
      </Button>
    )}
  </div>
);

const CanvasHeader = ({
  settings,
  draft,
  editor,
  setEditor,
  expanded,
  setExpanded,
  expandButton,
  onClose,
  saving,
  invalid,
  unsaved,
}: {
  draft: AutomationDraft;
  editor: boolean;
  setEditor: (value: boolean) => void;
  expanded: boolean;
  setExpanded: (value: boolean) => void;
  settings: ReactNode;
  expandButton: RefObject<HTMLButtonElement | null>;
  onClose?: () => void;
  saving: boolean;
  invalid: boolean;
  unsaved: boolean;
}) => (
  <header className={canvasHeader}>
    <CanvasTitle draft={draft} unsaved={unsaved} />
    <div className={canvasToolbar}>
      <CanvasPrimaryActions
        editor={editor}
        setEditor={setEditor}
        setExpanded={setExpanded}
        saving={saving}
        invalid={invalid}
      />
      <CanvasSaveActions
        draft={draft}
        saving={saving}
        unsaved={unsaved}
        invalid={invalid}
      />
    </div>
    <CanvasWindowActions
      settings={settings}
      expanded={expanded}
      setExpanded={setExpanded}
      expandButton={expandButton}
      onClose={onClose}
      saving={saving}
    />
  </header>
);

const CanvasErrorNotice = ({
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

const CanvasInvalidNotice = ({ issues }: { issues: DocumentIssue[] }) => (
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
    throw new Error("Automation canvas requires a draft");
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

/**
 * The open draft's flow and what blocks saving it, without a header: the
 * workspace canvas puts its own header above, and an Automation's page edits
 * in place under its page header.
 */
export const AutomationDraftEditor = ({
  settingsHost,
  editor,
  onEditStep,
  onAsk,
  className = "h-[min(78dvh,960px)]",
  headingLevel,
}: {
  editor: boolean;
  settingsHost: HTMLElement | null;
  /** The flow's own heading level under the host's headings. */
  headingLevel?: 2 | 3 | 4;
  /** A save problem's Step was chosen; the host shows the editor. */
  onAsk?: (text: string, focus: string) => void;
  onEditStep?: () => void;
  className?: string;
}) => {
  const { workspace, draft, issues, invalid, saving } =
    useAutomationDraftState();
  return (
    <>
      {workspace.error && (
        <CanvasErrorNotice
          error={workspace.error}
          draft={draft}
          saving={saving}
          invalid={invalid}
        />
      )}
      <SaveDiagnostics
        issues={workspace.diagnostics}
        onSelectStep={(id) => {
          onEditStep?.();
          focusAutomationStep(id);
        }}
      />
      {invalid && <CanvasInvalidNotice issues={issues} />}
      <fieldset
        className={cn("m-0 min-w-0 border-0 p-0", className)}
        disabled={saving}
      >
        <LazyAutomationFlow
          settingsHost={settingsHost}
          key={`${workspace.editorEpoch}:${draft.origin_artifact_id ?? ""}`}
          document={draft.document}
          saved={draft.base ? draft.original : null}
          suggestionPast={draft.suggestionPast}
          onFocusTarget={workspace.handleFocusTarget}
          onAsk={onAsk}
          variant="panel"
          mode={editor ? "edit" : "view"}
          frozen={saving}
          {...(headingLevel ? { headingLevel } : {})}
          onChange={(document) => workspace.editAutomation(document)}
          onValidityChange={(valid) => workspace.setEditorValid(valid)}
        />
      </fieldset>
    </>
  );
};

export const AutomationCanvasBody = ({
  wide,
  expanded,
  setExpanded,
  expandButton,
  onClose,
  initialEditor = false,
}: {
  wide: boolean;
  expanded: boolean;
  setExpanded: (value: boolean) => void;
  expandButton: RefObject<HTMLButtonElement | null>;
  onClose?: () => void;
  initialEditor?: boolean;
}) => {
  const { draft, invalid, unsaved, saving } = useAutomationDraftState();
  const [editor, setEditor] = useState(initialEditor || unsaved);
  const [settings, setSettings] = useState<HTMLDivElement | null>(null);
  return (
    <div
      className={cn(
        canvasInner,
        wide && "max-w-[1440px]",
        (unsaved || invalid) && phoneSaveInset
      )}
    >
      <CanvasHeader
        settings={editor && <div ref={setSettings} />}
        draft={draft}
        editor={editor}
        setEditor={setEditor}
        expanded={expanded}
        setExpanded={setExpanded}
        expandButton={expandButton}
        onClose={onClose}
        saving={saving}
        invalid={invalid}
        unsaved={unsaved}
      />
      <AutomationDraftEditor
        settingsHost={settings}
        editor={editor}
        onEditStep={() => setEditor(true)}
      />
      <p className="text-muted-foreground py-10">
        Draft changes do not execute. Run a saved Automation with Run now on its
        page.
      </p>
    </div>
  );
};
