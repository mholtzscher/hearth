import type { ReactNode } from "react";
import { Link as RouterLink } from "react-router-dom";

import { automationJsonFieldSource } from "../../../api/automation-json.ts";
import type {
  AutomationComparison,
  AutomationSequenceStatus,
  AutomationTrigger,
} from "../../../api/types.ts";
import { Card } from "../../../components/card.tsx";
import { linkClass } from "../../../components/link-styles.ts";
import { StatusChip } from "../../../components/status-chip.tsx";
import { assertNever, automationDurationText } from "../definition-tree";
import { unsafeNumber } from "../plain-wording";
import { SequenceStatus } from "./sequence-status";

/** Entity reference in a Trigger or Step: always a link to the Entity page,
    labeled with the resolved name when the lookup found one. */
export const AutomationEntityLink = ({
  entityId,
  labels,
}: {
  entityId: string;
  labels: ReadonlyMap<string, string>;
}) => {
  const name = labels.get(entityId);
  return (
    <RouterLink
      to={`/entities/${entityId}`}
      className={linkClass}
      title={entityId}
    >
      {name ?? entityId}
    </RouterLink>
  );
};

/** One comparison as `pointer operator operand`, e.g. `value eq true`. */
const comparisonText = (comparison: AutomationComparison): string => {
  const operand =
    automationJsonFieldSource(comparison, "operand") ??
    (unsafeNumber(comparison.operand)
      ? "Exact value unavailable"
      : JSON.stringify(comparison.operand));
  return `${comparison.value_pointer} ${comparison.operator} ${operand}`;
};

const triggerDescription = (
  trigger: Exclude<AutomationTrigger, { kind: "sequence" }>
): ReactNode => {
  switch (trigger.kind) {
    case "cron": {
      return trigger.expression;
    }
    case "entity_event": {
      return <>event name {trigger.event_name}</>;
    }
    case "observation": {
      return (
        <>
          dispositions {(trigger.dispositions ?? []).join(", ") || "—"}
          {(trigger.comparisons?.length ?? 0) > 0 && (
            <>
              {" "}
              · comparisons{" "}
              {trigger.comparisons?.map(comparisonText).join(" and ")}
            </>
          )}
          {(trigger.previous_comparisons?.length ?? 0) > 0 && (
            <>
              {" "}
              · previous comparisons{" "}
              {trigger.previous_comparisons?.map(comparisonText).join(" and ")}
            </>
          )}
        </>
      );
    }
    default: {
      return assertNever(trigger);
    }
  }
};

/** Readable Triggers: each one is an alternative reason the Automation starts. */
export const AutomationTriggerList = ({
  triggers,
  statuses,
  labels,
}: {
  triggers: AutomationTrigger[];
  statuses?: AutomationSequenceStatus[];
  labels: ReadonlyMap<string, string>;
}) => {
  if (triggers.length === 0) {
    return (
      <p className="text-muted-foreground text-label">No automatic triggers</p>
    );
  }
  return (
    <ul className="mt-1 grid gap-2">
      {triggers.map((trigger) => (
        <Card render={<li />} size="compact" key={trigger.id} className="py-2">
          <div className="flex flex-wrap items-center gap-2">
            <StatusChip status={trigger.kind} />
            <span className="text-label font-mono">{trigger.id}</span>
            {trigger.kind !== "cron" && trigger.kind !== "sequence" && (
              <>
                <span className="text-muted-foreground text-label">
                  matches
                </span>
                <AutomationEntityLink
                  entityId={trigger.entity_id}
                  labels={labels}
                />
              </>
            )}
          </div>
          {trigger.kind === "sequence" ? (
            <>
              {trigger.stages.length > 1 &&
                trigger.within_seconds !== undefined && (
                  <p className="text-label">
                    Finish within{" "}
                    {automationDurationText(trigger.within_seconds * 1000)}{" "}
                    after stage 1 is confirmed.
                  </p>
                )}
              <ol className="text-label grid gap-2 [overflow-wrap:anywhere]">
                {trigger.stages.map((stage, index) => {
                  const number = index + 1;
                  const total = trigger.stages.length;
                  const status = statuses?.find(
                    (item) =>
                      item.trigger_id === trigger.id &&
                      (item.rearming ? total : item.stage) === number
                  );
                  const active = status && !status.rearming;
                  return (
                    <li key={number} aria-current={active ? "step" : undefined}>
                      {total > 1 && (
                        <strong>
                          Stage {number}
                          {active && ` of ${total}`}
                        </strong>
                      )}
                      <div>
                        <AutomationEntityLink
                          entityId={stage.entity_id}
                          labels={labels}
                        />
                      </div>
                      <p>
                        <span>
                          {stage.comparisons.map(comparisonText).join(" and ")}
                        </span>{" "}
                        for{" "}
                        <span>
                          {automationDurationText(stage.for_seconds * 1000)}
                        </span>
                      </p>
                      {status && (
                        <SequenceStatus status={status} total={total} />
                      )}
                    </li>
                  );
                })}
              </ol>
            </>
          ) : (
            <p className="text-label mt-1 font-mono">
              {triggerDescription(trigger)}
            </p>
          )}
        </Card>
      ))}
    </ul>
  );
};
