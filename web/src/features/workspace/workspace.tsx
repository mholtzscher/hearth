import {
  createContext,
  useCallback,
  useContext,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import type { ReactNode } from "react";
import { useLocation } from "react-router-dom";

import { getAutomation } from "../../api/automations";
import type { AutomationSaveDiagnostic } from "../../api/automations";
import { getBaseUrl, setBaseUrl } from "../../api/client";
import { getDashboard } from "../../api/dashboards";
import type { Automation } from "../../api/types";
import { Button } from "../../components/button";
import { DecisionDialog } from "../../components/decision-dialog";
import {
  fromSavedAutomation,
  newAutomationDraft,
} from "../automations/document";
import type {
  AutomationDocument,
  AutomationDraft,
} from "../automations/document";
import { developmentNewAutomationPath } from "../automations/paths";
import type { PresentedArtifact } from "../conversation/runtime";
import {
  fromDashboard,
  draftContext,
  editDraft,
  isUneditedGeneratedView,
} from "../dashboards/draft";
import type { Draft } from "../dashboards/draft";
import type { ViewDefinition } from "../views/catalog";
import {
  selectedArtifactDraft,
  streamedArtifactDraft,
} from "./artifact-selection";
import {
  automationDraftContext,
  editAutomationDraft,
  isAutomationDraft,
} from "./draft";
import type { CanvasDraft } from "./draft";
import { useDraftPersistence } from "./draft-persistence";
import { SaveDiagnostics } from "./save-diagnostics";
import { useNavigationGuard } from "./use-navigation-guard";

interface WorkspaceValue {
  draft: Draft | null;
  draftVersion: number;
  error: string;
  saving: boolean;
  canvasDraft: CanvasDraft | null;
  automationDraft: AutomationDraft | null;
  automationContext: ReturnType<typeof automationDraftContext> | undefined;
  newAutomation: () => void;
  selectAutomation: (automation: Automation, onSelected?: () => void) => void;
  editAutomation: (document: AutomationDocument) => void;
  diagnostics: AutomationSaveDiagnostic[];
  editorValid: boolean;
  setEditorValid: (valid: boolean) => void;
  editorEpoch: number;
  selectArtifact: (
    artifact: PresentedArtifact,
    onSelected?: () => void,
    transition?: (action: () => void) => void
  ) => void;
  receiveArtifact: (
    artifact: PresentedArtifact,
    expectedVersion: number
  ) => void;
  openDashboard: (id: string) => Promise<void>;
  edit: (definition: ViewDefinition) => void;
  save: (asNew?: boolean) => Promise<boolean>;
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

const Context = createContext<WorkspaceValue | null>(null);
export const useOptionalWorkspace = () => useContext(Context);
export const useWorkspace = () => {
  const value = useContext(Context);
  if (!value) {
    throw new Error("Workspace is missing");
  }
  return value;
};

export const WorkspaceProvider = ({ children }: { children: ReactNode }) => {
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
  const [composerFocusRequested, setComposerFocusRequested] = useState(false);
  const finishComposerFocus = useCallback(
    () => setComposerFocusRequested(false),
    []
  );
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
  const clearDraft = useCallback(() => {
    setDraft(null);
    resetEditor();
    setError("");
  }, [resetEditor, setDraft]);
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
          setDraft(fromDashboard(dashboard));
          resetEditor();
          setError("");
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
    [draft, location.pathname, resetEditor, setDraft]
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
  const selectArtifact = useCallback(
    (
      item: PresentedArtifact,
      onSelected?: () => void,
      transition?: (action: () => void) => void
    ) => {
      if (item.artifact.kind === "unsupported") {
        setError(
          "This artifact cannot be edited in this Hearth version. Its original tool result is retained in the conversation."
        );
        return;
      }
      choose(async () => {
        const { artifact } = item;
        if (
          artifact.kind === "hearth.automation" &&
          artifact.mode === "reference"
        ) {
          loadSequence.current += 1;
          const sequence = loadSequence.current;
          const backend = getBaseUrl();
          const selectedVersion = draftVersionRef.current;
          try {
            const automation = await getAutomation(artifact.automation_id);
            if (
              sequence !== loadSequence.current ||
              backend !== getBaseUrl() ||
              selectedVersion !== draftVersionRef.current ||
              !editorValidRef.current
            ) {
              return;
            }
            draftBackend.current = backend;
            setDraft({
              ...fromSavedAutomation(automation),
              origin_artifact_id: artifact.artifact_id,
            });
            resetEditor();
            setError("");
            onSelected?.();
          } catch (error_) {
            if (
              sequence === loadSequence.current &&
              backend === getBaseUrl() &&
              selectedVersion === draftVersionRef.current
            ) {
              setError(
                error_ instanceof Error
                  ? error_.message
                  : "Could not load Automation."
              );
            }
          }
          return;
        }
        try {
          loadSequence.current += 1;
          draftBackend.current = getBaseUrl();
          const next = selectedArtifactDraft(item, draft);
          const apply = () => {
            setDraft(next);
            resetEditor();
            setError("");
            onSelected?.();
          };
          if (transition) {
            transition(apply);
          } else {
            apply();
          }
        } catch (error_) {
          setError(
            error_ instanceof Error
              ? error_.message
              : "Could not open artifact."
          );
        }
      });
    },
    [choose, draft, resetEditor, setDraft]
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
  const newAutomation = useCallback(() => {
    choose(() => {
      loadSequence.current += 1;
      draftBackend.current = getBaseUrl();
      setDraft(newAutomationDraft());
      resetEditor();
      setError("");
      navigateRetainingDraft(developmentNewAutomationPath);
    });
  }, [choose, navigateRetainingDraft, resetEditor, setDraft]);
  const selectAutomation = useCallback(
    (automation: Automation, onSelected?: () => void) => {
      choose(() => {
        loadSequence.current += 1;
        draftBackend.current = getBaseUrl();
        setDraft(fromSavedAutomation(automation));
        resetEditor();
        setError("");
        onSelected?.();
      });
    },
    [choose, resetEditor, setDraft]
  );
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
  const customize = useCallback(() => {
    if (editorValid) {
      setComposerFocusRequested(true);
      navigateRetainingDraft("/");
    }
  }, [editorValid, navigateRetainingDraft]);
  const changeBackend = useCallback(
    (url: string) => {
      const next = url.trim().replace(/\/$/u, "");
      if (next === getBaseUrl()) {
        return;
      }
      choose(() => {
        loadSequence.current += 1;
        clearDraft();
        setBaseUrl(next);
      });
    },
    [choose, clearDraft]
  );
  const startFresh = useCallback(
    (action: () => void) => {
      choose(() => {
        loadSequence.current += 1;
        clearDraft();
        action();
      });
    },
    [choose, clearDraft]
  );
  const dashboardDraft = isAutomationDraft(draft) ? null : draft;
  const automationDraft = isAutomationDraft(draft) ? draft : null;
  const canSave =
    editorValid && (!!automationDraft || !!draftContext(dashboardDraft));
  const value = useMemo(
    () => ({
      draft: dashboardDraft,
      canvasDraft: draft,
      automationDraft,
      diagnostics,
      automationContext:
        editorValid && automationDraft
          ? automationDraftContext(automationDraft)
          : undefined,
      newAutomation,
      selectAutomation,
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
      context: editorValid ? draftContext(dashboardDraft) : undefined,
    }),
    [
      automationDraft,
      changeBackend,
      closeDraft,
      composerFocusRequested,
      customize,
      dashboardDraft,
      diagnostics,
      discard,
      draft,
      draftVersion,
      edit,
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
      updateEditorValid,
    ]
  );
  return (
    <Context.Provider value={value}>
      {children}
      {confirming && (
        <DecisionDialog
          title="Keep your changes?"
          onClose={() => {
            if (!saving) {
              stay();
            }
          }}
        >
          <p className="text-muted-foreground mt-[14px] mb-5">
            This draft has unsaved changes. Save it, discard it, or stay here.
          </p>
          {!editorValid && (
            <output className="text-muted-foreground mt-[14px] mb-5 block">
              Fix or discard the invalid editor values before saving.
            </output>
          )}
          {error && (
            <p className="text-muted-foreground mt-[14px] mb-5" role="alert">
              {error}
            </p>
          )}
          <SaveDiagnostics issues={diagnostics} />
          <div className="flex flex-wrap justify-end gap-2">
            <Button
              variant="outline"
              size="touch"
              disabled={saving}
              onClick={stay}
            >
              Stay
            </Button>
            <Button
              variant="outline"
              size="touch"
              disabled={saving}
              onClick={() => {
                loadSequence.current += 1;
                setDraft(null);
                resetEditor();
                proceed();
              }}
            >
              Discard
            </Button>
            {error && draft?.base && (
              <>
                <Button
                  variant="outline"
                  size="touch"
                  disabled={saving}
                  onClick={() => {
                    reload().catch(() => null);
                    stay();
                  }}
                >
                  Reload saved version
                </Button>
                <Button
                  variant="outline"
                  size="touch"
                  disabled={saving || !canSave}
                  onClick={async () => {
                    const ok = await save(true);
                    if (ok) {
                      proceed();
                    }
                  }}
                >
                  Save as new
                </Button>
              </>
            )}
            <Button
              size="touch"
              disabled={saving || !canSave}
              onClick={async () => {
                const ok = await save();
                if (ok) {
                  proceed();
                }
              }}
            >
              {automationDraft?.document.definition.enabled
                ? "Save and enable"
                : "Save"}
            </Button>
          </div>
        </DecisionDialog>
      )}
    </Context.Provider>
  );
};
