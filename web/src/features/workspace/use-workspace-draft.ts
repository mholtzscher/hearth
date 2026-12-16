import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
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
import {
  extendsReview,
  reviewDraft,
  streamedArtifactDraft,
} from "./artifact-selection";
import { editAutomationDraft, isAutomationDraft } from "./draft";
import type { CanvasDraft } from "./draft";
import { useDraftPersistence } from "./draft-persistence";

export type ReviewDecision = "Accepted" | "Partly accepted" | "Rejected";
export const useWorkspaceDraft = () => {
  const [draftState, setDraftState] = useState<{
    draft: CanvasDraft | null;
    version: number;
    decisions: Record<string, string>;
  }>({ draft: null, version: 0, decisions: {} });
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
        ...current,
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
  // Stream events can arrive in one render. Resolve each link against the
  // preceding result in order, keeping async hashing out of state updaters.
  const pending = isAutomationDraft(draft) ? draft.review : undefined;
  const source = pending?.definition_json;
  const queued = pending?.queued[0];
  useEffect(() => {
    if (!source || !queued) {
      return;
    }
    const resolve = (chained: boolean) => {
      setDraftState((current) => {
        if (!isAutomationDraft(current.draft)) {
          return current;
        }
        const previous = current.draft.review;
        if (
          previous?.queued[0] !== queued ||
          previous.definition_json !== source
        ) {
          return current;
        }
        const review = {
          ...queued,
          queued: previous.queued.slice(1),
          artifactIds: chained
            ? [...previous.artifactIds, queued.artifact_id]
            : [queued.artifact_id],
          ...(chained && {
            base: previous.base,
            summary: `${previous.summary} · ${queued.summary}`,
            changes: [...previous.changes, ...queued.changes],
          }),
        };
        return { ...current, draft: { ...current.draft, review } };
      });
    };
    void extendsReview(source, queued)
      .catch(() => false)
      .then(resolve);
  }, [source, queued]);

  const handleReview = useCallback((id: string, decision: ReviewDecision) => {
    setDraftState((current) => {
      if (
        !isAutomationDraft(current.draft) ||
        current.draft.review?.artifact_id !== id
      ) {
        return current;
      }
      return {
        ...current,
        draft: { ...current.draft, review: undefined },
        decisions: {
          ...current.decisions,
          ...Object.fromEntries(
            current.draft.review.artifactIds.map((key) => [key, decision])
          ),
        },
      };
    });
  }, []);

  const receiveArtifact = useCallback(
    (item: PresentedArtifact, expectedVersion: number) => {
      const savingNow = savingRef.current;
      const valid = editorValidRef.current;
      const backendMatches = draftBackend.current === getBaseUrl();
      setDraftState((current) => {
        const changes = item.artifact.kind === "hearth.automation_changes";
        const review = reviewDraft(item, current.draft);
        const stale =
          !review &&
          (current.version !== expectedVersion ||
            (changes && current.draft?.dirty));
        if (savingNow || !valid || !backendMatches || stale) {
          if (!changes) {
            return current;
          }
          let reason =
            "The open draft changed. Open this suggestion to review it separately.";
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
              [item.artifact.artifact_id]: `Couldn’t apply · ${reason}`,
            },
          };
        }
        const next = review ?? streamedArtifactDraft(item, current.draft);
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
    handleFocusTarget,
    handleReview,
    decisions: draftState.decisions,
    selection: {
      receiveArtifact,
      draftVersion,
      draft,
      beginSelection,
      openAutomationReference,
      replaceDraft,
      setError,
    },
  };
};
