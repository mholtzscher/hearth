import { ApiError } from "../../../api/client.ts";
import type { Automation, AutomationRun } from "../../../api/types.ts";
import { Button } from "../../../components/button.tsx";
import { Card } from "../../../components/card.tsx";
import { ErrorBox } from "../../../components/error-box.tsx";
import { Facts } from "../../../components/facts.tsx";
import { Label } from "../../../components/label.tsx";
import { Switch } from "../../../components/switch.tsx";
import { blockedSkipId, manualRunProblem } from "../automation-requests";
import type { describeAutomationSteps } from "../definition-tree";
import { AutomationRunView } from "./run-view";

/** Plain-language explanation for a failed manual Run POST. The POST is
    non-idempotent, so the caller needs to know whether a Run may exist. */
const manualRunFailure = (error: unknown): string | null => {
  if (blockedSkipId(error)) {
    return "This Run was blocked. Hearth recorded a Skip in history.";
  }
  switch (manualRunProblem(error)) {
    case "busy": {
      return "This Automation already has a running Run, so no Run was created (409 automation_busy).";
    }
    case "admission_unavailable": {
      return "Automation admission is closed, so no Run was created (503 admission_unavailable).";
    }
    case "not_found": {
      return "This Automation no longer exists (404 not_found), so no Run was created.";
    }
    default: {
      return null;
    }
  }
};

export const AutomationEnablementCard = ({
  automation,
  conflictNotice,
  editing,
  error,
  loading,
  onToggle,
  stepSummary,
  toggleError,
  toggling,
}: {
  automation: Automation;
  conflictNotice: string | null;
  editing: boolean;
  error: Error | null;
  loading: boolean;
  onToggle: (enabled: boolean) => void;
  stepSummary: ReturnType<typeof describeAutomationSteps>;
  toggleError: Error | null;
  toggling: boolean;
}) => {
  const { definition } = automation;
  const uncertain = toggleError !== null && !(toggleError instanceof ApiError);
  return (
    <Card size="compact">
      <Facts
        rows={[
          ["Name", definition.name],
          ["Enabled", definition.enabled ? "yes" : "no"],
          ["Revision", String(automation.revision)],
          ["Created at", automation.created_at],
          ["Updated at", automation.updated_at],
          ["Triggers", String(definition.triggers.length)],
          ["Defined Steps", String(stepSummary.stepCount)],
          ["Commands", String(stepSummary.commandCount)],
          ["Notifications", String(stepSummary.notificationCount)],
          ["Functions", String(stepSummary.functionCount)],
        ]}
      />
      <div className="mt-3 flex items-center gap-2">
        <Switch
          id="automation-enabled"
          checked={definition.enabled}
          // A stale revision must not stay actionable.
          disabled={
            editing || toggling || loading || error !== null || uncertain
          }
          onCheckedChange={onToggle}
        />
        <Label htmlFor="automation-enabled" className="text-label">
          Enabled
        </Label>
        <span className="text-muted-foreground text-label font-mono">
          PUT /v1/automations/{"{id}"}
        </span>
      </div>
      <p className="text-muted-foreground text-label mt-1.5">
        Enablement governs automatic Runs; a manual Run works either way.
      </p>
      {conflictNotice && (
        <p
          role="alert"
          className="border-warning/35 bg-warning/10 text-warning text-label mt-2 rounded-md border px-2 py-1.5"
        >
          {conflictNotice}
        </p>
      )}
      {toggleError && <ErrorBox error={toggleError} />}
    </Card>
  );
};

export const AutomationManualRunCard = ({
  editing,
  labels,
  onRun,
  runError,
  runStarting,
  startedRun,
}: {
  editing: boolean;
  labels: ReadonlyMap<string, string>;
  onRun: () => void;
  runError: Error | null;
  runStarting: boolean;
  startedRun: AutomationRun | null;
}) => (
  <Card size="compact">
    <div className="flex items-center justify-between gap-2">
      <span className="text-label font-medium">Manual Run</span>
      <span className="text-muted-foreground text-label font-mono">
        POST /v1/automations/{"{id}"}/runs
      </span>
    </div>
    <p className="text-muted-foreground text-label mt-1.5">
      Starts one Run from the current definition snapshot. Each accepted request
      creates a distinct Run and there is no idempotency key, so an unconfirmed
      request is never retried: check the history before running again.
    </p>
    <div className="mt-3">
      <Button
        size="default"
        disabled={runStarting || !!editing}
        onClick={onRun}
      >
        {runStarting ? "Starting…" : "Run now"}
      </Button>
    </div>
    {runError && (
      <div className="mt-3">
        <ErrorBox error={runError} />
        <p className="text-muted-foreground text-label">
          {manualRunFailure(runError) ??
            "No Run outcome was confirmed for this request."}{" "}
          The POST was issued once and not retried.
        </p>
      </div>
    )}
    {startedRun && (
      <div className="mt-3">
        <AutomationRunView run={startedRun} labels={labels} />
        {startedRun.status === "running" && (
          <p className="text-muted-foreground text-label mt-2">
            Steps continue in the background: refresh the history below to
            follow them.
          </p>
        )}
      </div>
    )}
  </Card>
);
