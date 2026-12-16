import { automationPresentation } from "../../api/agent";
import type { Artifact, AutomationChanges } from "../../api/agent";
import type { PresentedArtifact } from "../conversation/runtime";
import { fromArtifact } from "../dashboards/draft";
import { fromAutomationArtifact, isAutomationDraft } from "./draft";
import type { CanvasDraft } from "./draft";

export const reviewDraft = (
  item: PresentedArtifact,
  draft: CanvasDraft | null
) => {
  const { artifact } = item;
  if (
    artifact.kind !== "hearth.automation_changes" ||
    !isAutomationDraft(draft)
  ) {
    return null;
  }
  const { base } = artifact;
  if (
    base.mode !== draft.mode ||
    (base.mode === "replace" &&
      (base.automation_id !== draft.base?.automation_id ||
        base.expected_revision !== draft.base.revision))
  ) {
    return null;
  }
  const pending = draft.review;
  if (
    pending?.artifactIds.includes(artifact.artifact_id) ||
    pending?.queued.some((entry) => entry.artifact_id === artifact.artifact_id)
  ) {
    return draft;
  }
  const review = pending
    ? { ...pending, queued: [...pending.queued, artifact] }
    : { ...artifact, artifactIds: [artifact.artifact_id], queued: [] };
  return { ...draft, review };
};

export const extendsReview = async (
  source: string,
  next: AutomationChanges
) => {
  const digest = await crypto.subtle.digest(
    "SHA-256",
    new TextEncoder().encode(source)
  );
  const hex = Array.from(new Uint8Array(digest), (byte) =>
    byte.toString(16).padStart(2, "0")
  ).join("");
  return hex === next.base.definition_sha256;
};

const presentation = (artifact: Artifact) =>
  artifact.kind === "hearth.automation_changes"
    ? automationPresentation(artifact)
    : artifact;

// An explicit selection can switch draft kinds. References load separately.
export const selectedArtifactDraft = (
  item: PresentedArtifact,
  draft: CanvasDraft | null
) => {
  const review = reviewDraft(item, draft);
  if (review) {
    return review;
  }
  const artifact = presentation(item.artifact);
  if (artifact.kind === "hearth.automation" && artifact.mode !== "reference") {
    return fromAutomationArtifact(
      artifact,
      isAutomationDraft(draft) ? draft : null
    );
  }
  return fromArtifact(item, isAutomationDraft(draft) ? null : draft);
};

// Whole proposals only replace a matching target. Changes can also open a fresh draft.
export const streamedArtifactDraft = (
  item: PresentedArtifact,
  draft: CanvasDraft | null
) => {
  const { artifact } = item;
  if (artifact.kind === "hearth.automation_changes") {
    return selectedArtifactDraft(item, draft);
  }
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
