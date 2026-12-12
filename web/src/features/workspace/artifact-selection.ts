import type { PresentedArtifact } from "../conversation/runtime";
import { fromArtifact } from "../dashboards/draft";
import { fromAutomationArtifact, isAutomationDraft } from "./draft";
import type { CanvasDraft } from "./draft";

// An explicit selection can switch draft kinds. References load separately.
export const selectedArtifactDraft = (
  item: PresentedArtifact,
  draft: CanvasDraft | null
) => {
  const { artifact } = item;
  if (artifact.kind === "hearth.automation" && artifact.mode !== "reference") {
    return fromAutomationArtifact(
      artifact,
      isAutomationDraft(draft) ? draft : null
    );
  }
  return fromArtifact(item, isAutomationDraft(draft) ? null : draft);
};

// A streamed proposal may only replace the current turn's matching target.
export const streamedArtifactDraft = (
  item: PresentedArtifact,
  draft: CanvasDraft | null
) => {
  if (item.artifact.kind === "hearth.automation") {
    if (!isAutomationDraft(draft) || item.artifact.mode === "reference") {
      return null;
    }
    if (item.artifact.mode !== draft.mode) {
      return null;
    }
    if (
      item.artifact.mode === "replace" &&
      (draft.mode !== "replace" ||
        draft.base.automation_id !== item.artifact.automation_id ||
        draft.base.revision !== item.artifact.expected_revision)
    ) {
      return null;
    }
    return fromAutomationArtifact(item.artifact, draft);
  }
  if (item.artifact.kind !== "hearth.view" || isAutomationDraft(draft)) {
    return null;
  }
  return fromArtifact(item, draft);
};
