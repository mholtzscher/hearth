import { createContext, useContext } from "react";

import type { AutomationSaveDiagnostic } from "../../api/automations";
import type { Automation } from "../../api/types";
import type {
  AutomationDocument,
  AutomationDraft,
  DocumentIssue,
} from "../automations/document";
import type { PresentedArtifact } from "../conversation/runtime";
import type { Draft, draftContext } from "../dashboards/draft";
import type { ViewDefinition } from "../views/catalog";
import type { ArtifactSelection } from "./artifact-selection";
import type { automationDraftContext } from "./draft";

interface WorkspaceValue {
  draft: Draft | null;
  draftVersion: number;
  error: string;
  saving: boolean;
  unsaved: boolean;
  canSave: boolean;
  automationIssues: DocumentIssue[];
  automationDraft: AutomationDraft | null;
  automationContext: ReturnType<typeof automationDraftContext> | undefined;
  newAutomation: (copy?: Automation) => void;
  selectAutomation: (automation: Automation, onSelected?: () => void) => void;
  handleFocusTarget: (focus?: string) => void;
  decisions: Record<string, string>;
  editAutomation: (document: AutomationDocument) => void;
  diagnostics: AutomationSaveDiagnostic[];
  editorValid: boolean;
  setEditorValid: (valid: boolean) => void;
  editorEpoch: number;
  selectArtifact: (
    artifact: ArtifactSelection,
    onSelected?: () => void,
    transition?: (action: () => void) => void
  ) => void;
  receiveArtifact: (
    artifact: PresentedArtifact,
    expectedVersion: number | null
  ) => void;
  openDashboard: (id: string) => Promise<void>;
  edit: (definition: ViewDefinition) => void;
  save: (
    asNew?: boolean,
    creation?: {
      chatOpen: boolean;
      onSaved: (id: string, artifacts: string[]) => void;
    }
  ) => Promise<boolean>;
  reload: () => Promise<void>;
  discard: () => Promise<void>;
  customize: () => void;
  closeDraft: (transition?: (action: () => void) => void) => void;
  composerFocusRequested: boolean;
  finishComposerFocus: () => void;
  navigateRetainingDraft: (path: string) => void;
  changeBackend: (url: string) => void;
  startFresh: (action: () => void) => void;
  context: ReturnType<typeof draftContext>;
}

export const WorkspaceContext = createContext<WorkspaceValue | null>(null);
export const useOptionalWorkspace = () => useContext(WorkspaceContext);
export const useWorkspace = () => {
  const value = useContext(WorkspaceContext);
  if (!value) {
    throw new Error("Workspace is missing");
  }
  return value;
};
