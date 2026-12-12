import { useCallback, useLayoutEffect, useRef, useState } from "react";
import { useLocation } from "react-router-dom";

import type { AutomationArtifact } from "../../api/agent";
import { getAutomation } from "../../api/automations";
import type { AutomationSaveDiagnostic } from "../../api/automations";
import { getBaseUrl } from "../../api/client";
import { getDashboard } from "../../api/dashboards";
import { fromSavedAutomation } from "../automations/document";
import type { AutomationDocument } from "../automations/document";
import type { PresentedArtifact } from "../conversation/runtime";
import { fromDashboard, editDraft } from "../dashboards/draft";
import type { ViewDefinition } from "../views/catalog";
import { streamedArtifactDraft } from "./artifact-selection";
import { editAutomationDraft, isAutomationDraft } from "./draft";
import type { CanvasDraft } from "./draft";
import { useDraftPersistence } from "./draft-persistence";

export const useWorkspaceDraft = () => {
  const [draftState, setDraftState] = useState<{
    draft: CanvasDraft | null;
    version: number;
  }>({ draft: null, version: 0 });
  const { draft, version: draftVersion } = draftState;
  const loadSequence = useRef(0);
  const draftBackend = useRef(getBaseUrl());
  const draftVersionRef = useRef(draftVersion);
  useLayoutEffect(() => {
    draftVersionRef.current = draftVersion;
  }, [draftVersion]);
  // User changes invalidate a turn's canvas updates; agent replacements retain its version.
  const setDraft = useCallback(
    (
      next:
        | CanvasDraft
        | null
        | ((current: CanvasDraft | null) => CanvasDraft | null)
    ) => {
      setDraftState((current) => ({
        draft: typeof next === "function" ? next(current.draft) : next,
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
    (next: CanvasDraft | null) => {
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
    cancelLoad();
    setDraft(null);
    resetEditor();
  }, [cancelLoad, resetEditor, setDraft]);
  const beginSelection = useCallback(() => {
    cancelLoad();
    draftBackend.current = getBaseUrl();
  }, [cancelLoad]);
  const openAutomationReference = useCallback(
    async (
      artifact: Extract<AutomationArtifact, { mode: "reference" }>,
      onSelected?: () => void
    ) => {
      cancelLoad();
      const sequence = loadSequence.current;
      const backend = getBaseUrl();
      const selectedVersion = draftVersionRef.current;
      const isCurrent = () =>
        sequence === loadSequence.current &&
        backend === getBaseUrl() &&
        selectedVersion === draftVersionRef.current;
      try {
        const automation = await getAutomation(artifact.automation_id);
        if (!isCurrent() || !editorValidRef.current) {
          return;
        }
        draftBackend.current = backend;
        replaceDraft({
          ...fromSavedAutomation(automation),
          origin_artifact_id: artifact.artifact_id,
        });
        onSelected?.();
      } catch (error_) {
        if (isCurrent()) {
          setError(
            error_ instanceof Error
              ? error_.message
              : "Could not load Automation."
          );
        }
      }
    },
    [cancelLoad, replaceDraft]
  );
  const location = useLocation();
  const locationRef = useRef(location.pathname);
  useLayoutEffect(() => {
    locationRef.current = location.pathname;
  }, [location.pathname]);
  const openDashboard = useCallback(
    async (id: string) => {
      loadSequence.current += 1;
      const sequence = loadSequence.current;
      const path = location.pathname;
      const backend = getBaseUrl();
      if (
        path.startsWith("/dashboards/") &&
        (isAutomationDraft(draft) || draft?.base?.dashboard_id !== id)
      ) {
        setDraft(null);
      }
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
    resetEditor,
    clearDraft,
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

  const receiveArtifact = useCallback(
    (item: PresentedArtifact, expectedVersion: number) => {
      if (savingRef.current || !editorValidRef.current) {
        return;
      }
      setDraftState((current) => {
        if (
          current.version !== expectedVersion ||
          draftBackend.current !== getBaseUrl()
        ) {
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
    cancelLoad,
    discardForLeave,
    openDashboard,
    saving,
    persist,
    reload,
    discard,
    receiveArtifact,
    selection: {
      draft,
      beginSelection,
      openAutomationReference,
      replaceDraft,
      setError,
    },
  };
};
