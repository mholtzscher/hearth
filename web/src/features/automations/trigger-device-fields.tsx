import type { ReactNode } from "react";

import type { Entity } from "../../api/types";
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from "../../components/collapsible";
import { Input } from "../../components/input";
import type { FlowFacts } from "./flow/flow-facts";
import { Pick, hint } from "./reading-fields";
import {
  canonicalNumber,
  displayNumber,
  eventNames,
  triggerReadings,
  words,
} from "./reading-values";
import type { Reading } from "./reading-values";
import {
  convertDuration,
  durationSeconds,
  isSwitch,
  retargetTrigger,
  sourceOptions,
} from "./trigger-draft";
import type {
  DeviceDraft,
  DurationUnit,
  PredicateDraft,
} from "./trigger-draft";

const optionsFor = (
  options: { value: string; label: string }[],
  value?: string
) => [
  { value: "", label: "Choose…", disabled: true },
  ...(value && !options.some((item) => item.value === value)
    ? [{ value, label: `${value} (unavailable)`, disabled: true }]
    : []),
  ...options,
];

const Operand = ({
  reading,
  source,
  typed,
  change,
}: {
  reading: Reading;
  source?: string;
  typed?: string;
  change: (source?: string, typed?: string) => void;
}) => {
  const { quantity, options } = reading;
  if (options) {
    const value =
      source === undefined ? "" : JSON.stringify(JSON.parse(source));
    return (
      <Pick
        label="Value"
        value={value}
        options={optionsFor(
          options.map((item) => ({
            label: item.label,
            value: JSON.stringify(item.value),
          })),
          value
        )}
        change={change}
      />
    );
  }
  let shown = "";
  if (
    quantity &&
    typed !== undefined &&
    (source === undefined || canonicalNumber(typed, reading) === source)
  ) {
    shown = typed;
  } else if (source !== undefined) {
    shown = quantity
      ? displayNumber(source, quantity)
      : String(JSON.parse(source));
  }
  return (
    <label className="text-label grid min-w-0 gap-1.5 font-medium">
      {quantity?.label ? `Value · ${quantity.label}` : "Value"}
      <Input
        size="auto"
        inputMode={quantity ? "decimal" : undefined}
        aria-invalid={typed !== undefined && source === undefined}
        value={shown}
        onChange={(event) => {
          const text = event.currentTarget.value;
          if (quantity) {
            change(canonicalNumber(text, reading), text);
          } else {
            change(JSON.stringify(text));
          }
        }}
      />
    </label>
  );
};

const equality = [
  { value: "eq", label: "Is" },
  { value: "ne", label: "Is not" },
];
const numeric = [
  ...equality,
  { value: "gt", label: "Above" },
  { value: "gte", label: "At least" },
  { value: "lt", label: "Below" },
  { value: "lte", label: "At most" },
];

export const PredicateFields = ({
  entity,
  test,
  onChange,
  crossing = false,
}: {
  entity: Entity;
  test: PredicateDraft;
  onChange: (test: PredicateDraft) => void;
  crossing?: boolean;
}) => {
  const readings = triggerReadings(entity).filter(
    (item) => !crossing || item.quantity
  );
  const reading = readings.find((item) => item.path === test.pointer);
  const field = test.pointer === undefined ? "" : JSON.stringify(test.pointer);
  return (
    <>
      {!readings.length && (
        <p className={hint}>No supported readings. Choose another Entity.</p>
      )}
      {(readings.length > 1 || !reading || reading.path !== "") && (
        <Pick
          label="Reading"
          value={field}
          options={optionsFor(
            readings.map((item) => ({
              value: JSON.stringify(item.path),
              label: item.label,
            })),
            field
          )}
          change={(value) => onChange({ pointer: JSON.parse(value) })}
        />
      )}
      {reading && !crossing && (
        <Pick
          label="Comparison"
          value={test.operator ?? ""}
          options={optionsFor(
            reading.quantity ? numeric : equality,
            test.operator
          )}
          change={(operator) =>
            onChange({
              ...test,
              operator: operator as PredicateDraft["operator"],
            })
          }
        />
      )}
      {reading && (
        <Operand
          key={`${entity.id}:${reading.path}`}
          reading={reading}
          source={test.operandSource}
          typed={test.operandText}
          change={(operandSource, operandText) =>
            onChange({ ...test, operandSource, operandText })
          }
        />
      )}
    </>
  );
};

export interface Duration {
  amount: string;
  unit: DurationUnit;
}

const units: DurationUnit[] = ["seconds", "minutes", "hours", "days"];

export const DurationFields = ({
  value: { amount, unit },
  onChange,
}: {
  value: Duration;
  onChange: (next: Duration) => void;
}) => (
  <div className="grid grid-cols-2 gap-2">
    <label className="text-label grid min-w-0 gap-1.5 font-medium">
      Duration
      <Input
        size="auto"
        inputMode="numeric"
        value={amount}
        aria-invalid={Boolean(amount && !durationSeconds(amount, unit))}
        onChange={(event) =>
          onChange({ amount: event.currentTarget.value, unit })
        }
      />
    </label>
    <Pick
      label="Unit"
      value={unit}
      options={units.map((value) => ({
        value,
        label: words(value),
        disabled:
          value !== unit && convertDuration(amount, unit, value) === undefined,
      }))}
      change={(next) => {
        const to = next as DurationUnit;
        const converted = convertDuration(amount, unit, to);
        if (converted !== undefined) {
          onChange({ amount: converted, unit: to });
        }
      }}
    />
  </div>
);

export const HoldFields = (props: {
  value: Duration;
  onChange: (next: Duration) => void;
}) => (
  <>
    <DurationFields {...props} />
    <p className={hint}>
      A matching report starts the wait. Repeats leave it running. A nonmatch
      cancels it. At expiry, Hearth checks the last recorded State.
    </p>
    <Collapsible>
      <CollapsibleTrigger>Timing details</CollapsibleTrigger>
      <CollapsiblePanel>
        <div className="text-label text-muted-foreground grid gap-2">
          <p>
            The wait starts when Core emits a matching report, not when you open
            the editor. The report must be at most 30 seconds old and emitted
            after startup and the last Automation update.
          </p>
          <p>
            Missing or nonmatching State ends the wait. Hearth checks recorded
            State, not continuous physical history.
          </p>
          <p>
            If the reading still matches, the wait finishes even if the
            Automation is busy or its Conditions aren’t met. To start another
            wait, the reading must stop matching and then match again. This
            still applies after a restart.
          </p>
          <p>
            A restart cancels pending waits. For those waits, the next eligible
            matching report starts the full wait again, even if the reading
            hasn’t changed. Saving changes, including Steps or enablement,
            clears all holds for this Automation.
          </p>
        </div>
      </CollapsiblePanel>
    </Collapsible>
  </>
);

type Observation = Extract<DeviceDraft, { kind: "observation" }>;

const ObservationFields = ({
  value,
  entity,
  onChange,
}: {
  value: Observation;
  entity: Entity;
  onChange: (next: Observation) => void;
}) => {
  const readings = triggerReadings(entity);
  const matches = [
    { value: "first-or-changed", label: "First report or whole State changes" },
    { value: "report", label: "Reports" },
  ];
  if (readings.some((item) => item.quantity)) {
    matches.push(
      { value: "rise", label: "Rises above" },
      { value: "fall", label: "Drops below" }
    );
  }
  if (isSwitch(entity)) {
    matches.push(
      { value: "on", label: "Turns on" },
      { value: "off", label: "Turns off" }
    );
  }
  const { match } = value;
  return (
    <>
      <Pick
        label="Start when"
        value={match ?? ""}
        options={optionsFor(matches, match)}
        change={(next) => {
          const test =
            next === "report" || next === "rise" || next === "fall"
              ? initialTest(entity)
              : undefined;
          onChange({ ...value, match: next as Observation["match"], test });
        }}
      />
      {match === "first-or-changed" && (
        <p className={hint}>Any change to this Entity’s State counts.</p>
      )}
      {match === "report" && (
        <p className={hint}>
          Includes the first matching report and identical repeats.
        </p>
      )}
      {(match === "rise" || match === "fall" || match === "report") && (
        <PredicateFields
          entity={entity}
          test={value.test ?? {}}
          crossing={match !== "report"}
          onChange={(test) => onChange({ ...value, test })}
        />
      )}
    </>
  );
};

// A scalar source is the reading itself. Never pick a channel or a child field.
const initialTest = (entity: Entity): PredicateDraft => {
  const readings = triggerReadings(entity);
  return readings.length === 1 && readings[0].path === ""
    ? { pointer: "" }
    : {};
};

const EventFields = ({
  entity,
  value,
  onChange,
}: {
  entity?: Entity;
  value: Extract<DeviceDraft, { kind: "entity_event" }>;
  onChange: (next: DeviceDraft) => void;
}) => {
  const names = entity && eventNames(entity);
  return (
    <>
      {names && names.length > 0 && (
        <Pick
          label="Event"
          options={optionsFor(
            names.map((name) => ({
              value: name,
              label: words(name),
            })),
            value.eventName
          )}
          value={value.eventName ?? ""}
          change={(eventName) => onChange({ ...value, eventName })}
        />
      )}
      {value.eventName && !names?.length && (
        <p className="text-label wrap-anywhere">
          Selected event: {words(value.eventName)}
        </p>
      )}
      {value.eventName && (
        <Collapsible>
          <CollapsibleTrigger>Technical details</CollapsibleTrigger>
          <CollapsiblePanel>
            <code className="text-label wrap-anywhere">{value.eventName}</code>
          </CollapsiblePanel>
        </Collapsible>
      )}
    </>
  );
};

export const DeviceFields = ({
  facts,
  stageFields,
  value,
  onChange,
}: {
  facts: FlowFacts;
  stageFields?: (entity: Entity) => ReactNode;
  value: DeviceDraft;
  onChange: (next: DeviceDraft) => void;
}) => {
  const { devices, entities } = sourceOptions(facts, value);
  const event = value.kind === "entity_event";
  const previous = facts.entities.find((item) => item.id === value.entityId);
  const entity = entities.some((item) => item.value === value.entityId)
    ? previous
    : undefined;
  const selectedId =
    !previous || previous.device_id === value.deviceId
      ? value.entityId
      : undefined;
  const chooseSource = (id: string) => {
    const source = facts.entities.find((item) => item.id === id);
    if (!source) {
      return;
    }
    const next = retargetTrigger(
      { ...value, deviceId: previous?.device_id },
      facts,
      source
    );
    if (
      next.kind !== "entity_event" &&
      next.test &&
      next.test.pointer === undefined
    ) {
      next.test = initialTest(source);
    }
    onChange(next);
  };
  return (
    <>
      <Pick
        label="Device"
        options={optionsFor(devices, value.deviceId)}
        value={value.deviceId ?? ""}
        change={(deviceId) => onChange({ ...value, deviceId })}
      />
      {value.deviceId && (
        <Pick
          label="Entity"
          options={optionsFor(entities, selectedId)}
          value={selectedId ?? ""}
          change={chooseSource}
        />
      )}
      {event && (
        <EventFields value={value} entity={entity} onChange={onChange} />
      )}
      {entity && value.kind === "observation" && (
        <ObservationFields value={value} entity={entity} onChange={onChange} />
      )}
      {entity && stageFields?.(entity)}
      {entity && !stageFields && value.kind === "held_state" && (
        <>
          <PredicateFields
            entity={entity}
            test={value.test}
            onChange={(test) => onChange({ ...value, test })}
          />
          <HoldFields
            value={value}
            onChange={(duration) => onChange({ ...value, ...duration })}
          />
        </>
      )}
    </>
  );
};
