import { automationJsonText } from "../../../api/automation-json.ts";
import type { AutomationSkip } from "../../../api/types.ts";
import { Facts } from "../../../components/facts.tsx";
import { RawJson } from "../../../components/raw-json.tsx";
import { StatusChip } from "../../../components/status-chip.tsx";
import { skipReasonNote } from "../run-evidence";
import { causeRows, ConditionDecisionView } from "./run-cause";
import { AutomationTriggerList } from "./trigger-description";

/** One Skip: the matched Fact, its reason, and the Trigger snapshots that matched. */
export const AutomationSkipView = ({
  skip,
  labels,
}: {
  skip: AutomationSkip;
  labels: ReadonlyMap<string, string>;
}) => (
  <div>
    <div className="flex flex-wrap items-center gap-2">
      <StatusChip label="skip" status={skip.reason} />
      <StatusChip label="cause" status={skip.cause.kind} />
      <span className="text-muted-foreground text-label">
        revision {skip.revision}
      </span>
    </div>
    <p className="text-muted-foreground text-label mt-1.5">
      {skipReasonNote(skip.reason)}
    </p>
    <Facts
      rows={[
        ["Skip id", skip.id],
        ["Automation", skip.automation_name],
        ["Skipped at", skip.skipped_at],
        ...causeRows(skip.cause, labels),
      ]}
    />
    <ConditionDecisionView decision={skip.condition_decision} />
    <h3 className="text-body mt-4 font-semibold">Matched Triggers</h3>
    <AutomationTriggerList triggers={skip.matched_triggers} labels={labels} />
    <RawJson
      value={skip}
      code={automationJsonText(skip)}
      title="Raw Skip JSON"
    />
  </div>
);
