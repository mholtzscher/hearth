import { useId, useState } from "react";

import { editJsonSource, jsonSourceAt } from "../../api/automation-json";
import type { JsonPath } from "../../api/automation-json";
import type { AutomationComparison, Entity } from "../../api/types";
import { Button } from "../../components/button";
import { Checkbox } from "../../components/checkbox";
import { Input } from "../../components/input";
import { Select } from "../../components/select";
import type { Context } from "./condition-editor";
import { documentValue, editAutomationDocument } from "./document";
import {
  canonicalNumber,
  compatible,
  defaultComparison,
  displayNumber,
  readingsFor,
} from "./reading-values";
import type { Reading } from "./reading-values";

const field = "grid min-w-0 grid-cols-1 gap-1.5 text-label font-medium";
export const hint = "text-label text-muted-foreground";
const q = JSON.stringify;
interface Option {
  value: string;
  label: string;
  disabled?: boolean;
}

export const Pick = ({
  label,
  value,
  options,
  change,
  size = "auto",
}: {
  label: string;
  value: string;
  options: Option[];
  change: (next: string) => void;
  size?: "auto" | "touch";
}) => {
  const id = useId();
  return (
    <div className={field}>
      <span id={id}>{label}</span>
      <Select
        size={size}
        aria-labelledby={id}
        className="w-full"
        value={value}
        options={options}
        onValueChange={(next) => {
          if (next !== null && next !== value) {
            change(next);
          }
        }}
      />
    </div>
  );
};

export const Checks = ({
  ctx,
  path,
  label,
  options,
  values,
}: {
  ctx: Context;
  path: JsonPath;
  label: string;
  options: Option[];
  values: string[];
}) => (
  <fieldset className="text-label grid min-w-0 gap-1">
    <legend className="font-medium">{label}</legend>
    {options.map((option) => {
      const checked = values.includes(option.value);
      return (
        <label className="flex min-h-9 items-center gap-2" key={option.value}>
          <Checkbox
            size="auto"
            checked={checked}
            disabled={checked && values.length === 1}
            onCheckedChange={(next) =>
              ctx.apply(
                path,
                q(
                  next
                    ? [...values, option.value]
                    : values.filter((item) => item !== option.value)
                )
              )
            }
          />
          {option.label}
        </label>
      );
    })}
  </fieldset>
);

export const DraftInput = ({
  ctx,
  path,
  label,
  shown,
  encode,
  error,
  numericSource,
  onAccepted,
  onReset,
  time = false,
}: {
  ctx: Context;
  path: JsonPath;
  label: string;
  shown: string;
  encode: (value: string) => string | undefined;
  error: string;
  numericSource?: string;
  onAccepted?: (text: string) => void;
  onReset?: () => void;
  time?: boolean;
}) => {
  const id = useId();
  const key = q(path);
  const draft = ctx.invalid[key];
  const invalid = draft !== undefined;
  const [typed, setTyped] = useState<{ text: string; source: string }>();
  const update = (value: string) => {
    ctx.commit((current) => {
      const raw = encode(value);
      if (raw === undefined) {
        ctx.setInvalid(key, value);
        return;
      }
      try {
        const next =
          raw === numericSource
            ? current
            : editAutomationDocument(current, path, raw);
        ctx.setInvalid(key, null);
        onAccepted?.(value);
        if (numericSource !== undefined) {
          setTyped({ text: value, source: raw });
        }
        return next;
      } catch {
        ctx.setInvalid(key, value);
      }
    });
  };
  return (
    <div className={field}>
      <label htmlFor={id}>{label}</label>
      <Input
        id={id}
        size="auto"
        className="w-full min-w-0"
        type={time ? "time" : "text"}
        inputMode={numericSource === undefined ? undefined : "decimal"}
        value={
          draft ??
          (typed && typed.source === numericSource ? typed.text : shown)
        }
        aria-invalid={invalid}
        aria-describedby={invalid ? `${id}-error` : undefined}
        onChange={(event) => update(event.target.value)}
      />
      {invalid && (
        <div
          className="text-destructive font-normal"
          id={`${id}-error`}
          role="alert"
        >
          {error}
          <Button
            variant="ghost"
            size="touch"
            onClick={() => {
              ctx.setInvalid(key, null);
              onReset?.();
            }}
          >
            Reset
          </Button>
        </div>
      )}
    </div>
  );
};

export const DevicePick = ({
  ctx,
  entityId,
  change,
  entities,
}: {
  ctx: Context;
  entityId: string;
  change: (entity: Entity) => void;
  entities: Entity[];
}) => {
  const counts = new Map<string, number>();
  for (const entity of entities) {
    counts.set(entity.name, (counts.get(entity.name) ?? 0) + 1);
  }
  const options = entities.map((entity) => ({
    value: entity.id,
    label:
      (counts.get(entity.name) ?? 0) > 1
        ? `${entity.name} · ${entity.id}`
        : entity.name,
  }));
  if (!options.some((option) => option.value === entityId)) {
    options.unshift({
      value: entityId,
      label:
        ctx.resources.entities.find((item) => item.id === entityId)?.name ??
        entityId,
    });
  }
  return (
    <Pick
      label="Device"
      value={entityId}
      options={options}
      change={(next) => {
        const entity = entities.find((item) => item.id === next);
        if (entity) {
          change(entity);
        }
      }}
    />
  );
};

// Patch only the three comparison members: a condition also owns its ID and freshness.
const patchComparison = (source: string, path: JsonPath, reading: Reading) => {
  let next = source;
  for (const [name, value] of Object.entries(defaultComparison(reading))) {
    next = editJsonSource(next, [...path, name], q(value));
  }
  return next;
};

export const retargetComparison = (
  source: string,
  path: JsonPath,
  comparison: AutomationComparison,
  readings: readonly Reading[]
) => {
  const same = readings.find((item) => item.path === comparison.value_pointer);
  const token = same?.quantity
    ? jsonSourceAt(source, [...path, "operand"])
    : undefined;
  return same && compatible(same, comparison, token)
    ? source
    : patchComparison(source, path, same ?? readings[0]);
};

const comparisons = [
  { value: "eq", label: "Is" },
  { value: "ne", label: "Is not" },
];
const numericComparisons = [
  ...comparisons,
  { value: "gt", label: "Is above" },
  { value: "gte", label: "Is at least" },
  { value: "lt", label: "Is below" },
  { value: "lte", label: "Is at most" },
];

const ReadingInput = ({
  ctx,
  path,
  reading,
  comparison,
}: {
  ctx: Context;
  path: JsonPath;
  reading: Reading;
  comparison: AutomationComparison;
}) => {
  if (reading.options) {
    return (
      <Pick
        label="State"
        options={reading.options.map((option) => ({
          ...option,
          value: String(option.value),
        }))}
        value={String(comparison.operand)}
        change={(next) =>
          ctx.apply(
            path,
            q(reading.field.value_type === "boolean" ? next === "true" : next)
          )
        }
      />
    );
  }
  const { quantity } = reading;
  if (!quantity) {
    return (
      <DraftInput
        ctx={ctx}
        path={path}
        label="Value"
        shown={String(comparison.operand)}
        encode={q}
        error="Enter a text value."
      />
    );
  }
  const source = documentValue(ctx.document, path);
  const shown = displayNumber(source, quantity);
  if (!shown || canonicalNumber(shown, reading) === undefined) {
    return (
      <p className={hint}>
        Edit this value in JSON to keep its full precision.
      </p>
    );
  }
  const { minimum, maximum, label } = quantity;
  const low =
    minimum === undefined ? "" : displayNumber(String(minimum), quantity);
  const high =
    maximum === undefined ? "" : displayNumber(String(maximum), quantity);
  const range = low && high ? ` from ${low} to ${high}` : "";
  const whole = reading.field.value_type === "integer" && quantity.scale === 1;
  return (
    <DraftInput
      ctx={ctx}
      path={path}
      label={label ? `${reading.label} (${label})` : reading.label}
      shown={shown}
      numericSource={source}
      encode={(value) => canonicalNumber(value, reading)}
      error={`Enter a ${whole ? "whole number" : "number"}${range}${label ? ` ${label}` : ""} that this device can represent.`}
    />
  );
};

export const ReadingFields = ({
  ctx,
  path,
  entityId,
  comparison,
}: {
  ctx: Context;
  path: JsonPath;
  entityId: string;
  comparison: AutomationComparison;
}) => {
  const entity = ctx.resources.entities.find((item) => item.id === entityId);
  const readings = readingsFor(entity);
  const reading = readings.find(
    (item) => item.path === comparison.value_pointer
  );
  const replace = (item: Reading) =>
    ctx.apply(
      path,
      patchComparison(documentValue(ctx.document, path), [], item)
    );
  const options: Option[] = readings.map((item) => ({
    value: item.path,
    label: item.label,
  }));
  if (!reading) {
    options.unshift({
      value: "saved",
      label: "Saved reading",
      disabled: true,
    });
  }
  const valid = reading && compatible(reading, comparison);
  return (
    <>
      {readings.length > 0 && options.length > 1 && (
        <Pick
          label="Reading"
          value={reading?.path ?? "saved"}
          options={options}
          change={(next) => {
            const item = readings.find((option) => option.path === next);
            if (item) {
              replace(item);
            }
          }}
        />
      )}
      {valid ? (
        <div className="grid grid-cols-2 gap-3">
          <Pick
            label="Comparison"
            value={comparison.operator}
            options={reading.quantity ? numericComparisons : comparisons}
            change={(next) => ctx.apply([...path, "operator"], q(next))}
          />
          <ReadingInput
            key={q([entityId, reading.path])}
            ctx={ctx}
            path={[...path, "operand"]}
            reading={reading}
            comparison={comparison}
          />
        </div>
      ) : (
        <>
          <p className={hint}>
            This saved comparison can’t be shown for this device. Its exact
            value is preserved.
          </p>
          {reading &&
            (reading.quantity ||
              reading.field.value_type === "string" ||
              reading.field.value_type === "boolean") && (
              <Button
                size="touch"
                variant="outline"
                onClick={() => replace(reading)}
              >
                Replace comparison
              </Button>
            )}
        </>
      )}
    </>
  );
};
