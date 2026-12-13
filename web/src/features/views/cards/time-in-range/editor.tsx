import { Field, FieldError, FieldLabel } from "@ui-sdk/react/field";
import { useState } from "react";
import type { z } from "zod";

import { Button } from "../../../../components/button";
import { Input } from "../../../../components/input";
import { Select } from "../../../../components/select";
import { quantityField } from "../../bindings/state-fields";
import type { SeriesWindow } from "../../bindings/types";
import { EditorField } from "../../editor/editor-label";
import { FieldSelect } from "../../editor/field-select";
import { TextField } from "../../editor/text-field";
import { timeInRangeSchema } from "./schema";

const windows: [SeriesWindow, string][] = [
  ["1h", "Last hour"],
  ["6h", "Last 6 hours"],
  ["24h", "Last 24 hours"],
  ["7d", "Last 7 days"],
];

type Value = z.infer<typeof timeInRangeSchema>;

/** The unit thresholds are written in: named by the catalog, or the Entity's own when its support declares it. */
const unitWords = (source: Value["source"]): string => {
  const unit = quantityField(source)?.quantity.unit;
  return typeof unit === "string" ? unit : "the sensor's own unit";
};

/** A number field that keeps intermediate text such as "-" or "2." while it is typed. */
const ThresholdInput = ({
  label,
  value,
  onChange,
}: {
  label: string;
  value: number;
  onChange: (value: number) => void;
}) => {
  const [text, setText] = useState(String(value));
  const [synced, setSynced] = useState(value);
  // NaN is this input's own report of unusable text: keep that text.
  if (!Object.is(value, synced)) {
    setSynced(value);
    if (!Number.isNaN(value) && Number(text) !== value) {
      setText(String(value));
    }
  }
  const invalid = text.trim() === "" || !Number.isFinite(Number(text));
  return (
    <Field invalid={invalid} className="my-2 grid gap-[5px]">
      <FieldLabel>{label}</FieldLabel>
      <Input
        size="auto"
        inputMode="decimal"
        value={text}
        onValueChange={(draft) => {
          setText(draft);
          // Unusable text goes up as NaN, which no saved view accepts, so
          // the editor blocks Save instead of keeping the previous number.
          const parsed = Number(draft);
          const next =
            draft.trim() !== "" && Number.isFinite(parsed)
              ? parsed
              : Number.NaN;
          setSynced(next);
          onChange(next);
        }}
      />
      {invalid && (
        <FieldError match className="text-destructive">
          Enter a number.
        </FieldError>
      )}
    </Field>
  );
};

const ascending = (thresholds: number[]): boolean =>
  thresholds.length < 2 || thresholds[0] < thresholds[1];

export const TimeInRangeEditor = ({
  value,
  onChange,
}: {
  value: Value;
  onChange: (value: Value) => void;
}) => {
  const unit = unitWords(value.source);
  const setThreshold = (index: number, next: number) =>
    onChange({
      ...value,
      thresholds: value.thresholds.map((entry, i) =>
        i === index ? next : entry
      ),
    });
  return (
    <>
      <TextField
        label="Label"
        value={value.label ?? ""}
        optional
        schema={timeInRangeSchema.shape.label}
        errorMessage="Use at most 120 characters for the label."
        onChange={(label) => onChange({ ...value, label: label || undefined })}
      />
      <FieldSelect
        source={value.source}
        onChange={(field) =>
          onChange({ ...value, source: { ...value.source, field } })
        }
      />
      <EditorField label="Time window">
        <Select
          size="auto"
          value={value.window}
          onValueChange={(selection) => {
            if (selection !== null) {
              onChange({ ...value, window: selection as SeriesWindow });
            }
          }}
          options={windows.map(([windowValue, label]) => ({
            value: windowValue,
            label,
          }))}
        />
      </EditorField>
      <fieldset>
        <legend>Thresholds, in {unit}</legend>
        <ThresholdInput
          label={
            value.thresholds.length === 1
              ? `Threshold (${unit})`
              : `Lower threshold (${unit})`
          }
          value={value.thresholds[0]}
          onChange={(next) => setThreshold(0, next)}
        />
        {value.thresholds.length === 2 && (
          <ThresholdInput
            label={`Upper threshold (${unit})`}
            value={value.thresholds[1]}
            onChange={(next) => setThreshold(1, next)}
          />
        )}
        {!ascending(value.thresholds) && (
          <p className="text-destructive">
            The upper threshold must be above the lower one.
          </p>
        )}
        {value.thresholds.length === 1 ? (
          <Button
            variant="outline"
            size="touch"
            type="button"
            onClick={() =>
              onChange({
                ...value,
                thresholds: [
                  value.thresholds[0],
                  value.thresholds[0] +
                    Math.max(1, Math.abs(value.thresholds[0]) / 10),
                ],
              })
            }
          >
            Add an upper threshold
          </Button>
        ) : (
          <Button
            variant="outline"
            size="touch"
            type="button"
            onClick={() =>
              onChange({ ...value, thresholds: [value.thresholds[0]] })
            }
          >
            Remove the upper threshold
          </Button>
        )}
      </fieldset>
    </>
  );
};
