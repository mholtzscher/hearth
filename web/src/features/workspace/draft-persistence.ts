import { useQueryClient } from "@tanstack/react-query";
import { useCallback, useLayoutEffect, useRef, useState } from "react";
import type { RefObject } from "react";

import {
  automationSaveDiagnostics,
  createAutomation,
  getAutomation,
  replaceAutomation,
} from "../../api/automations";
import type { AutomationSaveDiagnostic } from "../../api/automations";
import { ApiError, getBaseUrl, useBaseUrlVersion } from "../../api/client";
import {
  createDashboard,
  getDashboard,
  updateDashboard,
} from "../../api/dashboards";
import type { Automation } from "../../api/types";
import { reconcileAutomation } from "../automations/automation-queries";
import { fromSavedAutomation } from "../automations/document";
import type { AutomationDraft } from "../automations/document";
import { fromDashboard } from "../dashboards/draft";
import type { Draft } from "../dashboards/draft";
import type { ViewDefinition } from "../views/catalog";
import { readDefinition } from "../views/catalog/compatibility";
import { isAutomationDraft } from "./draft";
import type { WorkspaceDraft } from "./draft";

const saveAutomationDraft = (draft: AutomationDraft, asNew: boolean) => {
  if (!asNew && draft.mode === "replace") {
    return replaceAutomation(
      draft.base.automation_id,
      draft.base.revision,
      draft.document
    );
  }
  return createAutomation(draft.document);
};

const draftFromAutomationSave = (result: Automation) => {
  if (
    typeof result.id !== "string" ||
    !result.id ||
    !Number.isSafeInteger(result.revision) ||
    result.revision < 1
  ) {
    throw new Error("Invalid saved Automation identity.");
  }
  return fromSavedAutomation(result);
};

const saveDashboardDraft = (
  draft: Draft,
  definition: ViewDefinition,
  asNew: boolean
) => {
  if (!asNew && draft.base) {
    return updateDashboard(
      draft.base.dashboard_id,
      draft.base.revision,
      definition
    );
  }
  return createDashboard(definition);
};

const saveErrorMessage = (
  error_: unknown,
  draft: WorkspaceDraft,
  dispatched: boolean
) => {
  const noun = isAutomationDraft(draft) ? "Automation" : "dashboard";
  if (error_ instanceof ApiError && error_.status === 409) {
    return `This ${noun} changed elsewhere. Reload the saved version or save this draft as new.`;
  }
  if (error_ instanceof ApiError && error_.status === 404) {
    return `The saved ${noun} no longer exists. Save this draft as new.`;
  }
  if (error_ instanceof ApiError && error_.status < 500) {
    return error_.message;
  }
  if (!dispatched) {
    return error_ instanceof Error && !(error_ instanceof SyntaxError)
      ? error_.message
      : `Check the ${noun} draft before saving.`;
  }
  const status = error_ instanceof ApiError ? ` (HTTP ${error_.status})` : "";
  const advice = isAutomationDraft(draft)
    ? "Check the Automation library"
    : "Refresh the dashboard list";
  return `Hearth could not confirm whether the ${noun} was saved${status}. ${advice} before trying again.`;
};

export const useDraftPersistence = ({
  openDashboard,
  draftBackend,
  draft,
  setDraft,
  invalidateTurn,
  replaceDraft,
  setDiagnostics,
  setError,
}: {
  openDashboard: (id: string) => Promise<void>;
  draftBackend: RefObject<string>;
  draft: WorkspaceDraft | null;
  setDraft: (draft: WorkspaceDraft | null) => void;
  invalidateTurn: () => void;
  replaceDraft: (draft: WorkspaceDraft | null) => void;
  setDiagnostics: (issues: AutomationSaveDiagnostic[]) => void;
  setError: (message: string) => void;
}) => {
  const client = useQueryClient();
  const baseVersion = useBaseUrlVersion();
  const currentBaseVersion = useRef(baseVersion);
  useLayoutEffect(() => {
    currentBaseVersion.current = baseVersion;
  }, [baseVersion]);
  const [saving, setSaving] = useState(false);
  const savingRef = useRef(false);
  useLayoutEffect(() => {
    savingRef.current = saving;
  }, [saving]);
  const save = useCallback(
    async (asNew: boolean, onSaved: (id: string) => void): Promise<boolean> => {
      if (!draft || savingRef.current) {
        return false;
      }
      const backend = getBaseUrl();
      if (draftBackend.current !== backend) {
        setError(
          "The server changed. Return to the original server before saving this draft."
        );
        return false;
      }
      const view = isAutomationDraft(draft)
        ? null
        : readDefinition(draft.definition);
      if (view && view.status !== "supported") {
        setError("This view contains unsupported content and cannot be saved.");
        return false;
      }
      invalidateTurn();
      savingRef.current = true;
      setSaving(true);
      setDiagnostics([]);
      const sameCore = () =>
        currentBaseVersion.current === baseVersion && getBaseUrl() === backend;
      let saved = false;
      let dispatched = false;
      try {
        if (isAutomationDraft(draft)) {
          setError("");
          // Serialization can reject a local edit before a request is sent.
          const request = saveAutomationDraft(draft, asNew);
          dispatched = true;
          const result = await request;
          if (sameCore()) {
            const next = draftFromAutomationSave(result);
            // A library refresh must not delay leaving a saved draft.
            void reconcileAutomation(client, baseVersion, result);
            replaceDraft(next);
            onSaved(result.id);
            saved = true;
          }
        } else if (view?.status === "supported") {
          const request = saveDashboardDraft(draft, view.definition, asNew);
          dispatched = true;
          const result = await request;
          if (sameCore()) {
            setDraft(fromDashboard(result));
            // The conflict notice owns the focused Save as new button until settlement.
            setError("");
            onSaved(result.id);
            saved = true;
          }
        }
      } catch (error_) {
        if (sameCore()) {
          if (isAutomationDraft(draft)) {
            setDiagnostics(automationSaveDiagnostics(error_));
          }
          setError(saveErrorMessage(error_, draft, dispatched));
        }
      }
      savingRef.current = false;
      setSaving(false);
      return saved;
    },
    [
      baseVersion,
      client,
      draft,
      invalidateTurn,
      draftBackend,
      setDiagnostics,
      setError,
      replaceDraft,
      setDraft,
    ]
  );
  const restore = useCallback(
    async (action: "reload" | "discard") => {
      if (!draft?.base) {
        if (action === "discard") {
          replaceDraft(null);
        }
        return;
      }
      setSaving(true);
      try {
        if (isAutomationDraft(draft)) {
          const saved = await getAutomation(draft.base.automation_id);
          replaceDraft(fromSavedAutomation(saved));
        } else if (action === "reload") {
          await openDashboard(draft.base.dashboard_id);
        } else {
          const saved = await getDashboard(draft.base.dashboard_id);
          replaceDraft(fromDashboard(saved));
        }
      } catch (error_) {
        const fallback =
          action === "reload"
            ? "Could not reload saved definition."
            : "Could not reload dashboard.";
        setError(error_ instanceof Error ? error_.message : fallback);
      }
      setSaving(false);
    },
    [draft, openDashboard, replaceDraft, setError]
  );
  const reload = useCallback(() => restore("reload"), [restore]);
  const discard = useCallback(() => restore("discard"), [restore]);
  return {
    saving,
    savingRef,
    save,
    reload,
    discard,
  };
};
