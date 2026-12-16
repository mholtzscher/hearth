import { useQueryClient } from "@tanstack/react-query";
import { useCallback, useLayoutEffect, useRef, useState } from "react";
import { useLocation } from "react-router-dom";

import type { AutomationChanges } from "../../api/agent";
import type { AutomationSaveDiagnostic } from "../../api/automations";
import { getBaseUrl, useBaseUrlVersion } from "../../api/client";
import { getDashboard } from "../../api/dashboards";
import { automationDetailOptions } from "../automations/automation-queries";
import { fromSavedAutomation } from "../automations/document";
import type { AutomationDocument } from "../automations/document";
import type { PresentedArtifact } from "../conversation/runtime";
import { fromDashboard, editDraft } from "../dashboards/draft";
import type { ViewDefinition } from "../views/catalog";
import {
  applySuggestion,
  matchesSuggestion,
  streamedArtifactDraft,
} from "./artifact-selection";
import { editAutomationDraft, isAutomationDraft } from "./draft";
import type { WorkspaceDraft } from "./draft";
import { useDraftPersistence } from "./draft-persistence";

export const useWorkspaceDraft = () => {
  const [draftState, setDraftState] = useState<{
    draft: WorkspaceDraft | null;
    version: number;
    selectionVersion: number;
    decisions: Record<string, string>;
  }>({ draft: null, version: 0, selectionVersion: 0, decisions: {} });
  const { draft, version: draftVersion } = draftState;
  const loadSequence = useRef(0);
  const draftBackend = useRef(getBaseUrl());
  // User changes invalidate a turn's draft updates; agent replacements retain its version.
  const setDraft = useCallback(
    (
      next:
        | WorkspaceDraft
        | null
        | ((current: WorkspaceDraft | null) => WorkspaceDraft | null)
    ) => {
      loadSequence.current += 1;
      setDraftState((current) => ({
        ...current,
        draft: typeof next === "function" ? next(current.draft) : next,
        // Edits advance the version within a selection; replacements start a new one.
        selectionVersion:
          typeof next === "function"
            ? current.selectionVersion
            : current.version + 1,
        version: current.version + 1,
      }));
    },
    []
  );
  const [error, setError] = useState("");
  const [diagnostics, setDiagnostics] = useState<AutomationSaveDiagnostic[]>(
    []
  );
  const [editorValid, setEditorValid] = useState(true);
  const [editorEpoch, setEditorEpoch] = useState(0);
  const editorValidRef = useRef(true);
  const invalidateTurn = useCallback(() => {
    loadSequence.current += 1;
    setDraftState((current) => ({ ...current, version: current.version + 1 }));
  }, []);
  const updateEditorValid = useCallback(
    (valid: boolean) => {
      if (!valid && editorValidRef.current) {
        invalidateTurn();
      }
      editorValidRef.current = valid;
      setEditorValid(valid);
    },
    [invalidateTurn]
  );
  const resetEditor = useCallback(() => {
    updateEditorValid(true);
    setEditorEpoch((epoch) => epoch + 1);
    setDiagnostics([]);
  }, [updateEditorValid]);
  const replaceDraft = useCallback(
    (next: WorkspaceDraft | null) => {
      setDraft(next);
      resetEditor();
      setError("");
    },
    [resetEditor, setDraft]
  );
  const clearDraft = useCallback(() => replaceDraft(null), [replaceDraft]);
  const cancelLoad = useCallback(() => {
    loadSequence.current += 1;
  }, []);
  const discardForLeave = useCallback(() => {
    setDraft(null);
    resetEditor();
  }, [resetEditor, setDraft]);
  const beginSelection = useCallback(() => {
    cancelLoad();
    draftBackend.current = getBaseUrl();
  }, [cancelLoad]);
  const location = useLocation();
  const locationRef = useRef(location.pathname);
  useLayoutEffect(() => {
    locationRef.current = location.pathname;
  }, [location.pathname]);
  const client = useQueryClient();
  const baseVersion = useBaseUrlVersion();
  const openSavedChanges = useCallback(
    async (artifact: AutomationChanges, onSelected: () => void) => {
      if (artifact.base.mode !== "replace") {
        return;
      }
      cancelLoad();
      const sequence = loadSequence.current;
      const path = location.pathname;
      const backend = getBaseUrl();
      const isCurrent = () =>
        sequence === loadSequence.current &&
        path === locationRef.current &&
        backend === getBaseUrl();
      try {
        const automation = await client.fetchQuery(
          automationDetailOptions(baseVersion, artifact.base.automation_id)
        );
        if (!isCurrent() || !editorValidRef.current) {
          return;
        }
        draftBackend.current = backend;
        const { draft: next, status } = applySuggestion(
          fromSavedAutomation(automation),
          artifact
        );
        replaceDraft(next);
        setDraftState((current) => ({
          ...current,
          decisions: { ...current.decisions, [artifact.artifact_id]: status },
        }));
        onSelected();
      } catch (error_) {
        if (isCurrent()) {
          const reason =
            error_ instanceof Error
              ? error_.message
              : "Could not load Automation.";
          setDraftState((current) => ({
            ...current,
            decisions: {
              ...current.decisions,
              [artifact.artifact_id]: `Couldn’t apply: ${reason}`,
            },
          }));
        }
      }
    },
    [baseVersion, cancelLoad, client, location.pathname, replaceDraft]
  );
  const openDashboard = useCallback(
    async (id: string) => {
      loadSequence.current += 1;
      const path = location.pathname;
      const backend = getBaseUrl();
      if (
        path.startsWith("/dashboards/") &&
        (isAutomationDraft(draft) || draft?.base?.dashboard_id !== id)
      ) {
        setDraft(null);
      }
      const sequence = loadSequence.current;
      try {
        const dashboard = await getDashboard(id);
        if (
          sequence === loadSequence.current &&
          path === locationRef.current &&
          backend === getBaseUrl()
        ) {
          draftBackend.current = backend;
          replaceDraft(fromDashboard(dashboard));
        }
      } catch (error_) {
        if (sequence === loadSequence.current && path === locationRef.current) {
          setError(
            error_ instanceof Error
              ? error_.message
              : "Could not load dashboard."
          );
        }
      }
    },
    [draft, location.pathname, replaceDraft, setDraft]
  );
  const {
    saving,
    savingRef,
    save: persist,
    reload,
    discard,
  } = useDraftPersistence({
    openDashboard,
    draftBackend,
    draft,
    setDraft,
    invalidateTurn,
    replaceDraft,
    setDiagnostics,
    setError,
  });

  const editAutomation = useCallback(
    (document: AutomationDocument) => {
      setDraft((current) =>
        isAutomationDraft(current)
          ? editAutomationDraft(current, document)
          : current
      );
    },
    [setDraft]
  );
  const edit = useCallback(
    (nextDefinition: ViewDefinition) => {
      setDraft((current) =>
        current && !isAutomationDraft(current)
          ? editDraft(current, nextDefinition)
          : current
      );
    },
    [setDraft]
  );

  const handleFocusTarget = useCallback((focus?: string) => {
    setDraftState((current) =>
      isAutomationDraft(current.draft) && current.draft.focus !== focus
        ? { ...current, draft: { ...current.draft, focus } }
        : current
    );
  }, []);
  const receiveArtifact = useCallback(
    (item: PresentedArtifact, expectedVersion: number | null) => {
      const savingNow = savingRef.current;
      const valid = editorValidRef.current;
      const backendMatches = draftBackend.current === getBaseUrl();
      setDraftState((current) => {
        const { artifact } = item;
        const blocked = savingNow || !valid || !backendMatches;
        if (artifact.kind === "hearth.automation_changes") {
          if (
            expectedVersion !== null &&
            expectedVersion < current.selectionVersion
          ) {
            return {
              ...current,
              decisions: {
                ...current.decisions,
                [artifact.artifact_id]: "Not applied",
              },
            };
          }
          if (!blocked && matchesSuggestion(artifact, current.draft)) {
            const { draft: next, status } = applySuggestion(
              current.draft,
              artifact
            );
            return {
              ...current,
              draft: next,
              decisions: {
                ...current.decisions,
                [artifact.artifact_id]: status,
              },
            };
          }
          let reason = "Open this suggestion on its Automation.";
          if (savingNow) {
            reason =
              "The draft was being saved. Open this suggestion to try again.";
          }
          if (!valid) {
            reason = "Fix the unfinished field before opening this suggestion.";
          }
          return {
            ...current,
            decisions: {
              ...current.decisions,
              [artifact.artifact_id]: `Couldn’t apply: ${reason}`,
            },
          };
        }
        if (blocked || current.version !== expectedVersion) {
          return current;
        }
        const next = streamedArtifactDraft(item, current.draft);
        return next ? { ...current, draft: next } : current;
      });
    },
    [savingRef]
  );

  return {
    draft,
    draftVersion,
    editorValid,
    updateEditorValid,
    editorEpoch,
    diagnostics,
    error,
    edit,
    editAutomation,
    clearDraft,
    discardForLeave,
    openDashboard,
    saving,
    persist,
    reload,
    discard,
    receiveArtifact,
    handleFocusTarget,
    decisions: draftState.decisions,
    selection: {
      receiveArtifact,
      draftVersion,
      draft,
      beginSelection,
      openSavedChanges,
      replaceDraft,
      setError,
    },
  };
};
