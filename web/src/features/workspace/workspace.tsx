import { useCallback, useMemo, useState } from "react";
import type { ReactNode } from "react";

import { getBaseUrl, setBaseUrl } from "../../api/client";
import type { Automation } from "../../api/types";
import {
  automationDocumentIssues,
  fromSavedAutomation,
  newAutomationDraft,
} from "../automations/document";
import { developmentNewAutomationPath } from "../automations/paths";
import { draftContext, isUneditedGeneratedView } from "../dashboards/draft";
import { automationDraftContext, isAutomationDraft } from "./draft";
import { UnsavedChangesDialog } from "./unsaved-changes-dialog";
import { useArtifactSelection } from "./use-artifact-selection";
import { useNavigationGuard } from "./use-navigation-guard";
import { useWorkspaceDraft } from "./use-workspace-draft";
import { WorkspaceContext } from "./workspace-context";

export { useOptionalWorkspace, useWorkspace } from "./workspace-context";

export const WorkspaceProvider = ({ children }: { children: ReactNode }) => {
  const [composerFocusRequested, setComposerFocusRequested] = useState(false);
  const finishComposerFocus = useCallback(
    () => setComposerFocusRequested(false),
    []
  );
  const {
    draft,
    draftVersion,
    editorValid,
    updateEditorValid,
    editorEpoch,
    diagnostics,
    error,
    edit,
    handleFocusTarget,
    handleReview,
    decisions,
    editAutomation,
    clearDraft,
    cancelLoad,
    discardForLeave,
    openDashboard,
    saving,
    persist,
    reload,
    discard,
    receiveArtifact,
    selection,
  } = useWorkspaceDraft();
  const dashboardDraft = isAutomationDraft(draft) ? null : draft;
  const automationDraft = isAutomationDraft(draft) ? draft : null;
  const document = automationDraft?.document;
  const automationIssues = useMemo(
    () => (document ? automationDocumentIssues(document) : []),
    [document]
  );
  const unsaved = automationDraft?.mode === "create" || !!draft?.dirty;
  const { beginSelection, replaceDraft } = selection;
  const {
    choose,
    navigateRetainingDraft,
    navigateAfterAutomationSave,
    navigateAfterDashboardSave,
    confirming,
    proceed,
    stay,
  } = useNavigationGuard(draft?.dirty, editorValid, saving);
  const save = useCallback(
    (asNew = false) => {
      if (!draft || !editorValid) {
        return Promise.resolve(false);
      }
      const navigateAfterSave = isAutomationDraft(draft)
        ? navigateAfterAutomationSave
        : navigateAfterDashboardSave;
      return persist(asNew, (id) => navigateAfterSave(id, asNew));
    },
    [
      draft,
      editorValid,
      navigateAfterAutomationSave,
      navigateAfterDashboardSave,
      persist,
    ]
  );
  const closeDraft = useCallback(
    (transition?: (action: () => void) => void) => {
      if (saving) {
        return;
      }
      const close = transition ? () => transition(clearDraft) : clearDraft;
      if (
        draft &&
        !isAutomationDraft(draft) &&
        editorValid &&
        isUneditedGeneratedView(draft)
      ) {
        close();
      } else {
        choose(close);
      }
    },
    [choose, clearDraft, draft, editorValid, saving]
  );
  const selectArtifact = useArtifactSelection(selection, choose);
  const newAutomation = useCallback(() => {
    choose(() => {
      beginSelection();
      replaceDraft(newAutomationDraft());
      navigateRetainingDraft(developmentNewAutomationPath);
    });
  }, [choose, navigateRetainingDraft, beginSelection, replaceDraft]);
  const selectAutomation = useCallback(
    (automation: Automation, onSelected?: () => void) => {
      choose(() => {
        beginSelection();
        replaceDraft(fromSavedAutomation(automation));
        onSelected?.();
      });
    },
    [choose, beginSelection, replaceDraft]
  );
  const customize = useCallback(() => {
    if (editorValid) {
      setComposerFocusRequested(true);
      navigateRetainingDraft("/");
    }
  }, [editorValid, navigateRetainingDraft]);
  const startFresh = useCallback(
    (action: () => void) => {
      choose(() => {
        cancelLoad();
        clearDraft();
        action();
      });
    },
    [choose, cancelLoad, clearDraft]
  );
  const changeBackend = useCallback(
    (url: string) => {
      const next = url.trim().replace(/\/$/u, "");
      if (next === getBaseUrl()) {
        return;
      }
      startFresh(() => setBaseUrl(next));
    },
    [startFresh]
  );
  const context = useMemo(
    () => (editorValid ? draftContext(dashboardDraft) : undefined),
    [dashboardDraft, editorValid]
  );
  const value = useMemo(
    () => ({
      draft: dashboardDraft,
      canvasDraft: draft,
      context,
      unsaved,
      automationIssues,
      canSave: automationDraft
        ? editorValid && automationIssues.length === 0
        : !!context,
      automationDraft,
      diagnostics,
      automationContext:
        editorValid && automationDraft
          ? automationDraftContext(automationDraft)
          : undefined,
      newAutomation,
      selectAutomation,
      handleFocusTarget,
      handleReview,
      decisions,
      editAutomation,
      draftVersion,
      error,
      saving,
      editorValid,
      setEditorValid: updateEditorValid,
      editorEpoch,
      selectArtifact,
      receiveArtifact,
      openDashboard,
      edit,
      save,
      reload,
      discard,
      closeDraft,
      composerFocusRequested,
      finishComposerFocus,
      customize,
      navigateRetainingDraft,
      changeBackend,
      startFresh,
    }),
    [
      automationDraft,
      automationIssues,
      changeBackend,
      closeDraft,
      composerFocusRequested,
      context,
      customize,
      dashboardDraft,
      diagnostics,
      discard,
      draft,
      draftVersion,
      edit,
      handleFocusTarget,
      handleReview,
      decisions,
      editAutomation,
      editorEpoch,
      editorValid,
      error,
      finishComposerFocus,
      navigateRetainingDraft,
      newAutomation,
      openDashboard,
      receiveArtifact,
      reload,
      save,
      saving,
      selectArtifact,
      selectAutomation,
      startFresh,
      unsaved,
      updateEditorValid,
    ]
  );
  return (
    <WorkspaceContext.Provider value={value}>
      {children}
      {confirming && (
        <UnsavedChangesDialog
          stay={stay}
          proceed={proceed}
          discardAndLeave={() => {
            discardForLeave();
            proceed();
          }}
        />
      )}
    </WorkspaceContext.Provider>
  );
};
