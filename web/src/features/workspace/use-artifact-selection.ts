import { useCallback } from "react";
import { useNavigate } from "react-router-dom";

import { automationPath, newAutomationPath } from "../automations/paths";
import type { ArtifactSelection } from "./artifact-selection";
import { matchesSuggestion, selectedArtifactDraft } from "./artifact-selection";
import { isAutomationDraft } from "./draft";
import type { useWorkspaceDraft } from "./use-workspace-draft";

export const useArtifactSelection = (
  {
    draft,
    receiveArtifact,
    draftVersion,
    beginSelection,
    openSavedChanges,
    replaceDraft,
    setError,
  }: ReturnType<typeof useWorkspaceDraft>["selection"],
  choose: (action: () => void) => void,
  navigateRetainingDraft: (path: string) => void
) => {
  const navigate = useNavigate();
  return useCallback(
    (
      item: ArtifactSelection,
      onSelected?: () => void,
      transition?: (action: () => void) => void
    ) => {
      if (item.artifact.kind === "unsupported") {
        setError(
          "This artifact cannot be edited in this Hearth version. Its original tool result is retained in the conversation."
        );
        return;
      }
      const { artifact, conversationId } = item;
      const conversation = conversationId
        ? `?conversation=${encodeURIComponent(conversationId)}`
        : "";
      if (
        artifact.kind === "hearth.automation" &&
        artifact.mode === "reference"
      ) {
        navigate(automationPath(artifact.automation_id) + conversation);
        onSelected?.();
        return;
      }
      const selected = () => {
        if (artifact.kind !== "hearth.view") {
          const target =
            artifact.kind === "hearth.automation_changes"
              ? artifact.base
              : artifact;
          const path =
            target.mode === "create"
              ? newAutomationPath
              : automationPath(target.automation_id);
          navigateRetainingDraft(path + conversation);
        }
        onSelected?.();
      };
      if (
        isAutomationDraft(draft) &&
        (draft.origin_artifact_id === artifact.artifact_id ||
          draft.appliedSuggestions?.includes(artifact.artifact_id))
      ) {
        selected();
        return;
      }
      if (
        artifact.kind === "hearth.automation_changes" &&
        matchesSuggestion(artifact, draft)
      ) {
        receiveArtifact(item, draftVersion);
        selected();
        return;
      }
      choose(() => {
        if (
          artifact.kind === "hearth.automation_changes" &&
          artifact.base.mode === "replace"
        ) {
          void openSavedChanges(artifact, selected);
          return;
        }
        try {
          beginSelection();
          const next = selectedArtifactDraft(item, draft);
          const apply = () => {
            replaceDraft(next);
            selected();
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
    [
      choose,
      navigate,
      navigateRetainingDraft,
      receiveArtifact,
      draftVersion,
      draft,
      openSavedChanges,
      beginSelection,
      replaceDraft,
      setError,
    ]
  );
};
