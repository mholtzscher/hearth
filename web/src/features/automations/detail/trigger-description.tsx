import type { ReactNode } from "react";
import { Link as RouterLink } from "react-router-dom";

import type {
  AutomationComparison,
  AutomationTrigger,
} from "../../../api/types.ts";
import { Card } from "../../../components/card.tsx";
import { linkClass } from "../../../components/link-styles.ts";
import { StatusChip } from "../../../components/status-chip.tsx";
import { assertNever } from "../definition-tree";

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
const comparisonText = (comparison: AutomationComparison): string =>
  `${comparison.value_pointer} ${comparison.operator} ${JSON.stringify(comparison.operand)}`;

const triggerDescription = (trigger: AutomationTrigger): ReactNode => {
  switch (trigger.kind) {
    case "cron": {
      return trigger.expression;
    }
    case "entity_event": {
      return <>event name {trigger.event_name}</>;
    }
    case "held_state": {
      return (
        <>
          held for <span>{trigger.for_seconds} seconds</span> · comparisons{" "}
          <span>{trigger.comparisons.map(comparisonText).join(" and ")}</span>
        </>
      );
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
  labels,
}: {
  triggers: AutomationTrigger[];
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
        <Card asChild size="compact" key={trigger.id} className="py-2">
          <li>
            <div className="flex flex-wrap items-center gap-2">
              <StatusChip status={trigger.kind} />
              <span className="text-label font-mono">{trigger.id}</span>
              {trigger.kind !== "cron" && (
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
            <p className="text-label mt-1 font-mono">
              {triggerDescription(trigger)}
            </p>
          </li>
        </Card>
      ))}
    </ul>
  );
};
