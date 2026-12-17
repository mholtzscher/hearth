import { useCallback } from "react";

import type { PresentedArtifact } from "../conversation/runtime";
import { matchesSuggestion, selectedArtifactDraft } from "./artifact-selection";
import { isAutomationDraft } from "./draft";
import type { useWorkspaceDraft } from "./use-workspace-draft";

export const useArtifactSelection = (
  {
    draft,
    receiveArtifact,
    draftVersion,
    beginSelection,
    openAutomationReference,
    replaceDraft,
    setError,
  }: ReturnType<typeof useWorkspaceDraft>["selection"],
  choose: (action: () => void) => void
) =>
  useCallback(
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
      if (
        item.artifact.kind === "hearth.automation_changes" &&
        matchesSuggestion(item.artifact, draft)
      ) {
        if (!draft.appliedSuggestions?.includes(item.artifact.artifact_id)) {
          receiveArtifact(item, draftVersion);
        }
        onSelected?.();
        return;
      }
      choose(async () => {
        const { artifact } = item;
        if (
          artifact.kind === "hearth.automation" &&
          artifact.mode === "reference"
        ) {
          await openAutomationReference(artifact, onSelected);
          return;
        }
        if (
          artifact.kind === "hearth.automation_changes" &&
          artifact.base.mode === "replace"
        ) {
          await openAutomationReference(
            {
              kind: "hearth.automation",
              mode: "reference",
              schema_version: 1,
              automation_id: artifact.base.automation_id,
              artifact_id: artifact.artifact_id,
            },
            () => {
              receiveArtifact(item, draftVersion);
              onSelected?.();
            }
          );
          return;
        }
        if (
          artifact.kind === "hearth.automation" &&
          artifact.mode === "replace" &&
          (!isAutomationDraft(draft) ||
            draft.base?.automation_id !== artifact.automation_id ||
            draft.base.revision !== artifact.expected_revision)
        ) {
          await openAutomationReference(artifact, onSelected);
          return;
        }
        try {
          beginSelection();
          const next = selectedArtifactDraft(item, draft);
          const apply = () => {
            replaceDraft(next);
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
    [
      choose,
      receiveArtifact,
      draftVersion,
      draft,
      openAutomationReference,
      beginSelection,
      replaceDraft,
      setError,
    ]
  );
