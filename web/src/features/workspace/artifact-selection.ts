import { automationPresentation } from "../../api/agent";
import type { Artifact } from "../../api/agent";
import type { PresentedArtifact } from "../conversation/runtime";
import { fromArtifact } from "../dashboards/draft";
import { fromAutomationArtifact, isAutomationDraft } from "./draft";
import type { CanvasDraft } from "./draft";

const presentation = (artifact: Artifact) =>
  artifact.kind === "hearth.automation_changes"
    ? automationPresentation(artifact)
    : artifact;

// An explicit selection can switch draft kinds. References load separately.
export const selectedArtifactDraft = (
  item: PresentedArtifact,
  draft: CanvasDraft | null
) => {
  const artifact = presentation(item.artifact);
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
  const artifact = presentation(item.artifact);
  if (artifact.kind === "hearth.automation") {
    if (!isAutomationDraft(draft) || artifact.mode === "reference") {
      return null;
    }
    if (artifact.mode !== draft.mode) {
      return null;
    }
    if (
      artifact.mode === "replace" &&
      (draft.mode !== "replace" ||
        draft.base.automation_id !== artifact.automation_id ||
        draft.base.revision !== artifact.expected_revision)
    ) {
      return null;
    }
    return fromAutomationArtifact(artifact, draft);
  }
  if (artifact.kind !== "hearth.view" || isAutomationDraft(draft)) {
    return null;
  }
  return fromArtifact(item, draft);
};
