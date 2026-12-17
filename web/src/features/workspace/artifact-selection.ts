import { automationPresentation } from "../../api/agent";
import type { Artifact, AutomationChanges } from "../../api/agent";
import { applyChanges } from "../automations/changes";
import type { AutomationDraft } from "../automations/document";
import type { PresentedArtifact } from "../conversation/runtime";
import { fromArtifact } from "../dashboards/draft";
import {
  editAutomationDraft,
  fromAutomationArtifact,
  isAutomationDraft,
} from "./draft";
import type { CanvasDraft } from "./draft";

export const matchesSuggestion = (
  artifact: AutomationChanges,
  draft: CanvasDraft | null
): draft is AutomationDraft =>
  isAutomationDraft(draft) &&
  artifact.base.mode === draft.mode &&
  (artifact.base.mode === "create" ||
    artifact.base.automation_id === draft.base?.automation_id);

export const applySuggestion = (
  draft: AutomationDraft,
  artifact: AutomationChanges
) => {
  const { document, outcomes } = applyChanges(draft.document, artifact.changes);
  const failed = outcomes.find((outcome) => !outcome.applied);
  if (failed) {
    return { draft, status: `Couldn’t apply: ${failed.reason}` };
  }
  const past = draft.suggestionPast ?? [];
  return {
    draft: {
      ...editAutomationDraft(draft, document),
      suggestionPast:
        document.source === draft.document.source
          ? past
          : [...past, draft.document],
      appliedSuggestions: [
        ...(draft.appliedSuggestions ?? []),
        artifact.artifact_id,
      ],
    },
    status: "Applied to the draft",
  };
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
  const artifact = presentation(item.artifact);
  if (artifact.kind === "hearth.automation" && artifact.mode !== "reference") {
    const next = fromAutomationArtifact(
      artifact,
      isAutomationDraft(draft) ? draft : null
    );
    return item.artifact.kind === "hearth.automation_changes"
      ? { ...next, appliedSuggestions: [artifact.artifact_id] }
      : next;
  }
  return fromArtifact(item, isAutomationDraft(draft) ? null : draft);
};

// Whole proposals only replace a matching target.
export const streamedArtifactDraft = (
  item: PresentedArtifact,
  draft: CanvasDraft | null
) => {
  const { artifact } = item;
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
