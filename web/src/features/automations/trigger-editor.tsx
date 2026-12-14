import { useState } from "react";

import { editJsonSource } from "../../api/automation-json";
import type { JsonPath } from "../../api/automation-json";
import type {
  AutomationComparison,
  AutomationTrigger,
  Entity,
} from "../../api/types";
import { Button } from "../../components/button";
import { Input } from "../../components/input";
import { useHouseholdTime } from "../household/household-settings";
import { Field, q } from "./condition-editor";
import type { Context } from "./condition-editor";
import { documentValue, newDocumentID } from "./document";
import { plainSchedule } from "./plain-wording";
import {
  Checks,
  DevicePick,
  DraftInput,
  Pick,
  ReadingFields,
  hint,
  retargetComparison,
} from "./reading-fields";
import {
  defaultComparison,
  hasReadings,
  readingsFor,
  supportedNames,
  words,
} from "./reading-values";

const fields = "grid min-w-0 grid-cols-1 gap-3";
const repeats = [
  { value: "*", label: "Every day" },
  { value: "MON-FRI", label: "Weekdays" },
  { value: "SAT,SUN", label: "Weekends" },
  { value: "custom", label: "Custom" },
];

const days = ["SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"];
const digits = /^\d+$/u;
const cronField = (field: string, maximum: number) => {
  const number = (part: string) => {
    if (digits.test(part)) {
      return Number(part);
    }
    return maximum === 6 ? days.indexOf(part.toUpperCase()) : -1;
  };
  return field.split(",").every((component) => {
    const [range, step, ...extra] = component.split("/");
    if (
      extra.length ||
      (step !== undefined && !(digits.test(step) && Number(step) > 0))
    ) {
      return false;
    }
    if (range === "*") {
      return true;
    }
    const [first, last = first, ...rest] = range.split("-");
    return (
      !rest.length &&
      number(first) >= 0 &&
      number(first) <= number(last) &&
      number(last) <= maximum
    );
  });
};

const exactSchedule = (text: string) => {
  const [minute, hour, day, month, weekday, ...rest] = text
    .trim()
    .split(/\s+/u);
  return weekday &&
    !rest.length &&
    day === "*" &&
    month === "*" &&
    cronField(minute, 59) &&
    cronField(hour, 23) &&
    cronField(weekday, 6)
    ? q(text)
    : undefined;
};

const scheduleParts = (expression: string) => {
  const parts = expression.trim().split(/\s+/u);
  const [minute, hour] = parts;
  const weekdays = parts.at(-1);
  if (
    !weekdays ||
    !exactSchedule(expression) ||
    !digits.test(minute) ||
    !digits.test(hour)
  ) {
    return;
  }
  const repeat = weekdays
    .toUpperCase()
    .replace(/^1-5$/u, "MON-FRI")
    .replace(/^(?:0,6|6,0|SUN,SAT)$/u, "SAT,SUN");
  return {
    repeat: repeats.some((item) => item.value === repeat) ? repeat : "custom",
    time: [hour, minute]
      .map((item) => String(Number(item)).padStart(2, "0"))
      .join(":"),
  };
};

const encode = (time: string, repeat: string) => {
  if (!time) {
    return;
  }
  const [hour, minute] = time.split(":").map(Number);
  return q(`${minute} ${hour} * * ${repeat}`);
};

const Schedule = ({
  ctx,
  path,
  expression,
}: {
  ctx: Context;
  path: JsonPath;
  expression: string;
}) => {
  const { zone } = useHouseholdTime();
  const parts = scheduleParts(expression);
  // A complete prefix of a custom draft can itself be a simple schedule.
  const [selection, setSelection] = useState<{
    expression: string;
    mode: string;
  }>();
  if (selection && selection.expression !== expression) {
    setSelection(undefined);
  }
  const mode = selection?.mode ?? parts?.repeat ?? "custom";
  const custom = mode === "custom";
  const key = q(path);
  const invalid = ctx.invalid[key] !== undefined;
  const schedule = invalid ? undefined : plainSchedule(expression);
  return (
    <>
      <div className={custom ? fields : "grid grid-cols-2 gap-3"}>
        <Pick
          label="Schedule"
          value={mode}
          options={repeats}
          change={(next) => {
            if (invalid) {
              return;
            }
            if (next !== "custom" && parts) {
              ctx.apply(path, encode(parts.time, next));
              setSelection(undefined);
              return;
            }
            if (next !== "custom") {
              ctx.setInvalid(key, "");
            }
            setSelection({ expression, mode: next });
          }}
        />
        {custom ? (
          <DraftInput
            ctx={ctx}
            path={path}
            label="Exact cron"
            shown={expression}
            encode={exactSchedule}
            onAccepted={(text) =>
              setSelection({ expression: text, mode: "custom" })
            }
            error="Use minute, hour, * * and days of the week, for example 30 17 * * MON-FRI."
          />
        ) : (
          <DraftInput
            ctx={ctx}
            path={path}
            label="Time"
            shown={parts?.time ?? ""}
            onReset={() => setSelection(undefined)}
            time
            encode={(value) => encode(value, mode)}
            error="Enter a time."
          />
        )}
      </div>
      <p className={hint} aria-live="polite">
        {schedule ? `${words(schedule)} · ` : ""}Household time
        {zone ? ` (${zone})` : ""}
      </p>
    </>
  );
};

const Comparisons = ({
  ctx,
  path,
  values,
  label,
  entity,
  required = false,
}: {
  ctx: Context;
  path: JsonPath;
  values: AutomationComparison[] | undefined;
  label: string;
  entity: Entity | undefined;
  required?: boolean;
}) => {
  const [first] = readingsFor(entity);
  return (
    <section className="grid min-w-0 grid-cols-1 gap-3 border-t pt-3">
      <h3 className="text-label font-semibold">{label}</h3>
      {values?.map((comparison, index) => (
        <div className={fields} key={index}>
          <ReadingFields
            ctx={ctx}
            path={[...path, index]}
            entityId={entity?.id ?? ""}
            comparison={comparison}
          />
          {(!required || values.length > 1) && (
            <Button
              variant="ghost"
              size="touch"
              onClick={() =>
                values.length === 1
                  ? ctx.apply(path, undefined)
                  : ctx.sequence(path, (children) =>
                      children.filter((_, i) => i !== index)
                    )
              }
            >
              Remove comparison
            </Button>
          )}
        </div>
      ))}
      <Button
        variant="outline"
        size="touch"
        disabled={!first || values?.length === 8}
        onClick={() => {
          const source = q(defaultComparison(first));
          if (values) {
            ctx.sequence(path, (children) => [...children, source]);
          } else {
            ctx.apply(path, `[${source}]`);
          }
        }}
      >
        Add comparison
      </Button>
    </section>
  );
};

const events = (entity: Entity) => supportedNames(entity, "/events/names");
const eventDevice = (entity: Entity) =>
  events(entity).length > 0 || entity.type === "hearth.enumevent/v1";

type DeviceTrigger = Exclude<AutomationTrigger, { kind: "cron" }>;
const changeDevice = (
  ctx: Context,
  path: JsonPath,
  trigger: DeviceTrigger,
  entity: Entity
) => {
  let source = editJsonSource(
    documentValue(ctx.document, path),
    ["entity_id"],
    q(entity.id)
  );
  if (trigger.kind === "entity_event") {
    const names = events(entity);
    if (names.length && !names.includes(trigger.event_name)) {
      source = editJsonSource(source, ["event_name"], q(names[0]));
    }
  } else {
    const readings = readingsFor(entity);
    const previous =
      trigger.kind === "observation" ? trigger.previous_comparisons : undefined;
    for (const [key, values] of [
      ["comparisons", trigger.comparisons],
      ["previous_comparisons", previous],
    ] as const) {
      for (const [index, comparison] of (values ?? []).entries()) {
        source = retargetComparison(source, [key, index], comparison, readings);
      }
    }
  }
  ctx.apply(path, source);
};

const DeviceFields = ({
  ctx,
  path,
  trigger,
}: {
  ctx: Context;
  path: JsonPath;
  trigger: DeviceTrigger;
}) => {
  const { entities } = ctx.resources;
  const entity = entities.find((item) => item.id === trigger.entity_id);
  const names = entity ? events(entity) : [];
  return (
    <>
      <DevicePick
        ctx={ctx}
        entityId={trigger.entity_id}
        entities={entities.filter(
          trigger.kind === "entity_event" ? eventDevice : hasReadings
        )}
        change={(next) => changeDevice(ctx, path, trigger, next)}
      />
      {trigger.kind === "entity_event" &&
        (names.length ? (
          <Pick
            label="Event"
            value={trigger.event_name}
            options={[...new Set([...names, trigger.event_name])].map(
              (value) => ({ value, label: words(value) })
            )}
            change={(next) => ctx.apply([...path, "event_name"], q(next))}
          />
        ) : (
          <Field ctx={ctx} path={[...path, "event_name"]} label="Event name" />
        ))}
      {trigger.kind === "held_state" && (
        <Field
          ctx={ctx}
          path={[...path, "for_seconds"]}
          label="Held for · seconds"
          raw
        />
      )}
      {trigger.kind === "observation" && (
        <Checks
          ctx={ctx}
          path={[...path, "dispositions"]}
          label="Start when"
          values={trigger.dispositions}
          options={[
            { value: "applied", label: "The reading changes" },
            { value: "unchanged", label: "The reading stays the same" },
          ]}
        />
      )}
      {trigger.kind !== "entity_event" && (
        <Comparisons
          ctx={ctx}
          path={[...path, "comparisons"]}
          values={trigger.comparisons}
          entity={entity}
          label="Current reading"
          required={trigger.kind === "held_state"}
        />
      )}
      {trigger.kind === "observation" && (
        <Comparisons
          ctx={ctx}
          path={[...path, "previous_comparisons"]}
          values={trigger.previous_comparisons}
          entity={entity}
          label="Previous reading"
        />
      )}
    </>
  );
};

const kinds = [
  { value: "cron", label: "Schedule" },
  { value: "observation", label: "Reading reported" },
  { value: "entity_event", label: "Device event" },
  { value: "held_state", label: "State held for a time" },
];

export const TriggerEditor = ({
  ctx,
  triggerId,
  onAdd,
  onRemove,
}: {
  ctx: Context;
  triggerId: string | undefined;
  onAdd: (id: string, source: string) => void;
  onRemove: (index: number) => void;
}) => {
  const [kind, setKind] = useState("cron");
  const { triggers } = ctx.document.definition;
  const [eventName, setEventName] = useState("");
  const entity = ctx.resources.entities.find(
    kind === "entity_event" ? eventDevice : hasReadings
  );
  const event =
    kind === "entity_event" && entity ? events(entity)[0] : undefined;
  const needsName = kind === "entity_event" && entity && !event;
  const add = () => {
    const id = newDocumentID(ctx.document, "trigger");
    if (kind === "cron") {
      onAdd(id, q({ id, kind, expression: "0 7 * * *" }));
      return;
    }
    if (!entity) {
      return;
    }
    const base = { id, kind, entity_id: entity.id };
    if (kind === "entity_event") {
      onAdd(id, q({ ...base, event_name: event ?? eventName }));
    } else if (kind === "observation") {
      onAdd(id, q({ ...base, dispositions: ["applied"] }));
    } else {
      onAdd(
        id,
        q({
          ...base,
          comparisons: [defaultComparison(readingsFor(entity)[0])],
          for_seconds: 1,
        })
      );
    }
  };
  return (
    <section className={fields}>
      {triggers.length === 0 && <p className={hint}>Manual start only</p>}
      {triggers.map((trigger, index) => {
        if (trigger.id !== triggerId) {
          return null;
        }
        const path: JsonPath = ["triggers", index];
        return (
          <div key={trigger.id} className={fields}>
            {trigger.kind === "cron" ? (
              <Schedule
                ctx={ctx}
                path={[...path, "expression"]}
                expression={trigger.expression}
              />
            ) : (
              <DeviceFields ctx={ctx} path={path} trigger={trigger} />
            )}
            <Button
              variant="ghost"
              size="touch"
              onClick={() => onRemove(index)}
            >
              Remove Trigger
            </Button>
          </div>
        );
      })}
      <div className="grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-end gap-2 border-t pt-3">
        <Pick
          label="Trigger type"
          options={kinds}
          value={kind}
          change={setKind}
        />
        <Button
          variant="outline"
          size="touch"
          disabled={
            (kind !== "cron" && !entity) || (needsName && !eventName.trim())
          }
          onClick={add}
        >
          Add Trigger
        </Button>
      </div>
      {needsName && (
        <label className="text-label grid gap-1.5">
          Event name for {entity.name}
          <Input size="auto" value={eventName} onValueChange={setEventName} />
        </label>
      )}
    </section>
  );
};
