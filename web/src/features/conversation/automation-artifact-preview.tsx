import { useQuery } from "@tanstack/react-query";
import { ArrowRightIcon, WorkflowIcon } from "lucide-react";
import { useMemo } from "react";

import { automationPresentation } from "../../api/agent";
import type { AutomationArtifact, AutomationChanges } from "../../api/agent";
import { automationJsonSource } from "../../api/automation-json";
import { ApiError, useBaseUrlVersion } from "../../api/client";
import { problemCode } from "../../api/problem";
import type { Automation } from "../../api/types";
import { Badge } from "../../components/badge";
import { Button } from "../../components/button";
import { Card } from "../../components/card";
import { Notice } from "../../components/notice";
import { cn } from "../../lib/utils";
import { automationDetailOptions } from "../automations/automation-queries";
import { readAutomationDocument } from "../automations/document";
import type { AutomationDocument } from "../automations/document";
import { LazyAutomationFlow } from "../automations/flow/lazy-automation-flow";
import {
  artifactAction,
  artifactFrame,
  artifactHeader,
  artifactIcon,
  artifactSummary,
  artifactTitle,
} from "./artifact-styles";

const savedPreview = (automation: Automation) => ({
  revision: automation.revision,
  document: readAutomationDocument(automationJsonSource(automation.definition)),
});

const proposalState = (
  artifact: AutomationArtifact,
  saved: ReturnType<typeof savedPreview> | undefined,
  missing: boolean
) => {
  if (artifact.mode === "reference") {
    return {
      summary: "Saved reference · current definition",
      state: "open",
    };
  }
  if (artifact.mode === "create") {
    return saved && !missing
      ? {
          summary: `Saved as ${saved.document.definition.name}`,
          state: "open",
        }
      : {
          summary: "New Automation · not saved",
          state: "draft",
        };
  }
  if (missing) {
    return { summary: "No longer saved", state: "open" };
  }
  // A newer revision counts as saved even if the proposal was edited before Save.
  if (saved && saved.revision > artifact.expected_revision) {
    return {
      summary: `Saved as revision ${saved.revision}`,
      state: "open",
    };
  }
  const unsaved = saved?.revision === artifact.expected_revision;
  return {
    summary: `Changes to revision ${artifact.expected_revision}${unsaved ? " · not saved" : ""}`,
    state: unsaved ? "draft" : "unknown",
  };
};

const parseProposal = (
  artifact: Exclude<AutomationArtifact, { mode: "reference" }>
): { document: AutomationDocument | null; error: string } => {
  try {
    return {
      document: readAutomationDocument(artifact.definition_json),
      error: "",
    };
  } catch (error_) {
    return {
      document: null,
      error:
        error_ instanceof Error
          ? error_.message
          : "Invalid Automation proposal.",
    };
  }
};

const isMissing = (error: unknown) =>
  (error instanceof ApiError && error.status === 404) ||
  problemCode(error) === "not_found";

const usePreview = (
  artifact: AutomationArtifact,
  active: boolean,
  linkedAutomationId?: string
) => {
  const reference = artifact.mode === "reference";
  const id =
    artifact.mode === "create" ? linkedAutomationId : artifact.automation_id;
  const saved = useQuery({
    ...automationDetailOptions(useBaseUrlVersion(), id ?? ""),
    enabled: active && !!id,
    select: savedPreview,
  });
  const missing = isMissing(saved.error);
  const { summary, state } = proposalState(artifact, saved.data, missing);
  const proposal = useMemo(
    () => (artifact.mode === "reference" ? null : parseProposal(artifact)),
    [artifact]
  );
  const document = reference ? saved.data?.document : proposal?.document;
  let error = proposal?.error;
  if (reference && saved.error && !document) {
    error = missing
      ? "This Automation no longer exists. Its earlier tool result is retained below."
      : "Could not load this Automation. Open it in Automations to try again.";
  }
  return {
    document,
    error,
    loading: !document && !error && active,
    summary,
    unsaved: state === "draft",
    openId: state === "open" ? id : undefined,
    baseline:
      artifact.mode === "replace" && state === "draft"
        ? saved.data?.document
        : undefined,
  };
};

const dockedSuggestion = (
  changes: AutomationChanges | null,
  status: string | undefined,
  openId: string | undefined,
  docked: boolean,
  onApply?: () => void
) => {
  const applied = docked && status === "Applied to the draft";
  const retry = changes && !applied && !openId ? onApply : undefined;
  return {
    applied,
    retry,
    decision: status ?? (retry ? "Not applied" : undefined),
  };
};

export const AutomationArtifactPreview = ({
  artifact: source,
  linkedAutomationId,
  status,
  open,
  active,
  onSelect,
  onApply,
}: {
  artifact: AutomationArtifact | AutomationChanges;
  status?: string;
  open: boolean;
  active: boolean;
  linkedAutomationId?: string;
  onApply?: () => void;
  onSelect?: (artifact: AutomationArtifact | AutomationChanges) => void;
}) => {
  const changes = source.kind === "hearth.automation_changes" ? source : null;
  const artifact = useMemo(
    () =>
      source.kind === "hearth.automation_changes"
        ? automationPresentation(source)
        : source,
    [source]
  );
  const showFlow = !open && !!onSelect;
  const { document, error, baseline, loading, summary, unsaved, openId } =
    usePreview(artifact, active, linkedAutomationId);
  const { applied, retry, decision } = dockedSuggestion(
    changes,
    status,
    openId,
    !onSelect,
    onApply
  );
  const selection: AutomationArtifact | AutomationChanges = openId
    ? {
        kind: "hearth.automation",
        schema_version: artifact.schema_version,
        artifact_id: artifact.artifact_id,
        mode: "reference",
        automation_id: openId,
      }
    : source;
  return (
    <Card
      className={cn(
        artifactFrame,
        "flex flex-col gap-3",
        open && "border-violet/45"
      )}
    >
      <div className={artifactHeader}>
        <span className={artifactIcon}>
          <WorkflowIcon className="size-5" aria-hidden="true" />
        </span>
        <div>
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <h3 className={artifactTitle}>
              {changes?.summary ?? document?.definition.name ?? "Automation"}
            </h3>
            {unsaved && !applied && (
              <Badge variant="outline">
                <span className="text-warning">Unsaved draft</span>
              </Badge>
            )}
          </div>
          <p className={artifactSummary}>
            {summary}
            {decision && (
              <span className="text-violet-text block">{decision}</span>
            )}
          </p>
        </div>
        {retry && (
          <Button
            variant="outline"
            size="touch"
            className={artifactAction(false)}
            onClick={retry}
          >
            Apply to draft
          </Button>
        )}
        {onSelect && (
          <Button
            variant={open ? "ghost" : "outline"}
            size="touch"
            className={artifactAction(open)}
            onClick={() => onSelect(selection)}
          >
            {openId ? "Open" : "Review and save"}{" "}
            <ArrowRightIcon aria-hidden="true" />
          </Button>
        )}
      </div>
      {error && <Notice role="alert">{error}</Notice>}
      {showFlow && document && (
        <LazyAutomationFlow
          document={document}
          saved={baseline}
          variant="preview"
          headingLevel={4}
        />
      )}
      {loading && <output className="block">Loading Automation…</output>}
    </Card>
  );
};
