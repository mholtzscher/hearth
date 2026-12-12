import { useQuery } from "@tanstack/react-query";
import { useMemo } from "react";
import { useParams, useSearchParams } from "react-router-dom";

import { automationJsonText } from "../api/automation-json.ts";
import { useBaseUrlVersion } from "../api/client.ts";
import { problemCode } from "../api/problem.ts";
import type {
  Automation,
  AutomationHistorySummary,
  Collection,
} from "../api/types.ts";
import { Button } from "../components/button.tsx";
import { ErrorBox } from "../components/error-box.tsx";
import { PageHeader } from "../components/page-header.tsx";
import { RawJson } from "../components/raw-json.tsx";
import { StatusChip } from "../components/status-chip.tsx";
import {
  automationDetailOptions,
  automationDetailSchema,
} from "../features/automations/automation-queries";
import {
  automationReferenceIds,
  useEntityLabels,
} from "../features/automations/automation-requests";
import { AutomationDefinitionView } from "../features/automations/detail/automation-definition";
import { AutomationHistorySection } from "../features/automations/detail/history-section";
import { useAutomationActions } from "../features/automations/detail/use-automation-actions";
import { useAutomationHistory } from "../features/automations/detail/use-automation-history";
import { Canvas } from "../features/dashboards/canvas";
import { useOptionalWorkspace } from "../features/workspace/workspace";

const AutomationDetailHeader = ({
  automation,
  automationId,
  editing,
  error,
  loading,
  onRefresh,
  onCloseDraft,
}: {
  automation: Automation | null;
  automationId: string;
  editing: boolean;
  error: Error | null;
  loading: boolean;
  onRefresh: () => void;
  onCloseDraft?: () => void;
}) => (
  <>
    <PageHeader
      title={automation?.definition.name ?? "Automation"}
      description={
        <span className="text-label font-mono break-all">{automationId}</span>
      }
    >
      {automation && (
        <StatusChip
          status={automation.definition.enabled ? "enabled" : "disabled"}
        />
      )}
      {automation && (
        <StatusChip label="revision" status={String(automation.revision)} />
      )}
      <Button size="default" variant="outline" onClick={onRefresh}>
        Refresh
      </Button>
      {loading && (
        <span className="text-muted-foreground text-label">Loading…</span>
      )}
    </PageHeader>
    {error && <ErrorBox error={error} />}
    {error && automation && (
      <output>Automation not refreshed. Showing the last result.</output>
    )}
    {editing && <Canvas automationEditing onClose={onCloseDraft} />}
  </>
);

// Development walks every Step. Keep the original exact-JSON object when
// supported, and clear any earlier actionable definition on an unknown Step.
const selectDevelopmentAutomation = (automation: Automation) =>
  automationDetailSchema.safeParse(automation).success ? automation : null;

const visibleAutomation = (
  data: Automation | null,
  error: Error | null
): Automation | null =>
  error !== null && problemCode(error) === "not_found" ? null : data;

const historyIsVisible = (
  data: Automation | null,
  history: Collection<AutomationHistorySummary> | null,
  historyError: Error | null
): boolean => data !== null || history !== null || historyError !== null;

const AutomationDetailContent = ({
  automationId,
  baseVersion,
}: {
  automationId: string;
  baseVersion: number;
}) => {
  const workspace = useOptionalWorkspace();
  const [searchParams] = useSearchParams();
  const linkedEntryId = searchParams.get("history_id") ?? undefined;

  const result = useQuery({
    ...automationDetailOptions(baseVersion, automationId),
    select: selectDevelopmentAutomation,
  });
  const { data = null, isFetching: loading, refetch } = result;
  const error = loading ? null : result.error;
  const refresh = async () => {
    const { isSuccess } = await refetch({ cancelRefetch: false });
    return isSuccess;
  };

  const {
    entry,
    entryError,
    entryLoading,
    goToNextHistoryPage,
    history,
    historyError,
    historyLoading,
    refreshHistoryAndSelection,
    selectEntry,
    selectedEntryId,
    setHistoryCursor,
  } = useAutomationHistory({ automationId, linkedEntryId });

  // A failed definition refresh keeps the previous read in `data`, but a
  // `not_found` means the current Automation is gone: treat it as absent for the
  // header, definition, actions, and raw JSON. Retained history is read from its
  // own endpoint and stays visible.
  const automation = visibleAutomation(data, error);
  const definition = automation?.definition;

  const {
    conflictNotice,
    refreshDefinition,
    runError,
    runNow,
    runStarting,
    setEnabled,
    startedRun,
    toggleError,
    toggling,
  } = useAutomationActions({
    automation,
    automationId,
    baseVersion,
    refresh,
    selectEntry,
    setHistoryCursor,
  });

  // A definition 404 must not hide retained history, so the History section
  // renders when either read produced something to show.
  const showHistory = historyIsVisible(data, history, historyError);
  const labels = useEntityLabels(
    useMemo(
      () => automationReferenceIds(definition, entry, startedRun),
      [definition, entry, startedRun]
    )
  );
  const editing =
    workspace?.automationDraft?.base?.automation_id === automationId;

  return (
    <div>
      <AutomationDetailHeader
        automation={automation}
        automationId={automationId}
        editing={editing}
        error={error}
        loading={loading}
        onRefresh={refreshDefinition}
        onCloseDraft={workspace?.closeDraft}
      />
      {result.data === null && !loading && !error && (
        <p role="alert">
          This Automation cannot be shown here. It contains an unsupported Step.
        </p>
      )}
      {automation && (
        <AutomationDefinitionView
          automation={automation}
          conflictNotice={conflictNotice}
          editing={editing}
          error={error}
          labels={labels}
          loading={loading}
          onEdit={
            workspace ? () => workspace.selectAutomation(automation) : undefined
          }
          onRun={runNow}
          onToggle={setEnabled}
          runError={runError}
          runStarting={runStarting}
          startedRun={startedRun}
          toggleError={toggleError}
          toggling={toggling}
        />
      )}
      <AutomationHistorySection
        entry={entry}
        entryError={entryError}
        entryLoading={entryLoading}
        history={history}
        historyError={historyError}
        historyLoading={historyLoading}
        labels={labels}
        onNextPage={goToNextHistoryPage}
        onRefresh={refreshHistoryAndSelection}
        onSelectEntry={selectEntry}
        selectedEntryId={selectedEntryId}
        showHistory={showHistory}
      />
      {automation && (
        <RawJson
          value={automation}
          code={automationJsonText(automation)}
          title="Raw automation JSON"
        />
      )}
    </div>
  );
};

const AutomationDetailPage = () => {
  const { automationId = "" } = useParams();
  const baseVersion = useBaseUrlVersion();
  return (
    <AutomationDetailContent
      key={`${automationId}:${baseVersion}`}
      baseVersion={baseVersion}
      automationId={automationId}
    />
  );
};

export default AutomationDetailPage;
