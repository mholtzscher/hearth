import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useMemo, useState } from "react";
import type { ReactNode } from "react";

import { getBaseUrl, setBaseUrl, useBaseUrlVersion } from "../../api/client";
import type { Automation } from "../../api/types";
import { automationDetailOptions } from "../automations/automation-queries";
import {
  automationDocumentIssues,
  fromSavedAutomation,
  newAutomationDraft,
} from "../automations/document";
import type { DraftChange } from "../automations/draft-changes";
import { draftChanges } from "../automations/draft-changes";
import { cachedFlowFacts } from "../automations/flow/flow-facts";
import { automationPath, newAutomationPath } from "../automations/paths";
import { SaveAutomationDialog } from "../automations/save-automation-dialog";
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
    decisions,
    editAutomation,
    clearDraft,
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
  // A whole replacement opened from a conversation carries the proposed
  // definition only. Its page loads the saved one for the graph and Save.
  const proposal =
    isAutomationDraft(draft) && draft.pendingProposal ? draft.base : null;
  const version = useBaseUrlVersion();
  const baseline = useQuery({
    ...automationDetailOptions(version, proposal?.automation_id ?? ""),
    enabled: false,
    select: fromSavedAutomation,
  });
  const saved = baseline.data?.document;
  const automationDraft = useMemo(() => {
    if (!isAutomationDraft(draft)) {
      return null;
    }
    return saved ? { ...draft, original: saved } : draft;
  }, [draft, saved]);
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
  } = useNavigationGuard(
    draft?.dirty,
    editorValid,
    saving,
    automationDraft &&
      (automationDraft.base
        ? automationPath(automationDraft.base.automation_id)
        : newAutomationPath)
  );
  const client = useQueryClient();
  const [confirmation, setConfirmation] = useState<{
    resolve: (saved: boolean) => void;
    document: NonNullable<typeof document>;
    changes: DraftChange[];
  }>();
  const save = useCallback(
    (
      asNew = false,
      creation?: {
        chatOpen: boolean;
        onSaved: (id: string, artifacts: string[]) => void;
      }
    ) => {
      if (
        !draft ||
        !editorValid ||
        saving ||
        confirmation ||
        (!asNew && proposal && !saved)
      ) {
        return Promise.resolve(false);
      }
      if (!asNew && automationDraft?.base && automationDraft.dirty) {
        const { rows: changes } = draftChanges(
          automationDraft.original,
          automationDraft.document,
          cachedFlowFacts(client, version)
        );
        if (changes.length) {
          const { promise, resolve } = Promise.withResolvers<boolean>();
          setConfirmation({
            resolve,
            changes,
            document: automationDraft.document,
          });
          return promise;
        }
      }
      const navigateAfterSave = isAutomationDraft(draft)
        ? navigateAfterAutomationSave
        : navigateAfterDashboardSave;
      return persist(asNew, (id) => {
        if (creation) {
          const ids = new Set(automationDraft?.appliedSuggestions);
          if (automationDraft?.origin_artifact_id) {
            ids.add(automationDraft.origin_artifact_id);
          }
          creation.onSaved(id, [...ids]);
          clearDraft();
        }
        navigateAfterSave(id, asNew, creation?.chatOpen);
      });
    },
    [
      draft,
      automationDraft,
      version,
      client,
      confirmation,
      proposal,
      saved,
      saving,
      clearDraft,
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
  const selectArtifact = useArtifactSelection(
    selection,
    choose,
    navigateRetainingDraft
  );
  const newAutomation = useCallback(
    (copy?: Automation) => {
      choose(() => {
        beginSelection();
        replaceDraft(newAutomationDraft(copy));
        navigateRetainingDraft(newAutomationPath);
      });
    },
    [choose, navigateRetainingDraft, beginSelection, replaceDraft]
  );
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
        clearDraft();
        action();
      });
    },
    [choose, clearDraft]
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
      draftVersion,
      edit,
      handleFocusTarget,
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
      {confirmation && automationDraft && (
        <SaveAutomationDialog
          name={automationDraft.original.definition.name}
          changes={confirmation.changes}
          onClose={() => {
            setConfirmation(undefined);
            confirmation.resolve(false);
          }}
          onSave={() => {
            if (confirmation.document !== automationDraft.document) {
              const { rows } = draftChanges(
                automationDraft.original,
                automationDraft.document,
                cachedFlowFacts(client, version)
              );
              if (rows.length) {
                setConfirmation({
                  ...confirmation,
                  changes: rows,
                  document: automationDraft.document,
                });
              } else {
                setConfirmation(undefined);
                confirmation.resolve(false);
              }
              return;
            }
            setConfirmation(undefined);
            void persist(false, (id) =>
              navigateAfterAutomationSave(id, false)
            ).then(confirmation.resolve);
          }}
        />
      )}
      {confirming && !confirmation && (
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
