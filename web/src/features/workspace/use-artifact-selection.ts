import { useCallback } from "react";

import type { PresentedArtifact } from "../conversation/runtime";
import { selectedArtifactDraft } from "./artifact-selection";
import type { useWorkspaceDraft } from "./use-workspace-draft";

export const useArtifactSelection = (
  {
    draft,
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
      choose(async () => {
        const { artifact } = item;
        if (
          artifact.kind === "hearth.automation" &&
          artifact.mode === "reference"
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
      draft,
      openAutomationReference,
      beginSelection,
      replaceDraft,
      setError,
    ]
  );
