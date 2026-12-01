import type { z } from "zod";

import { Button } from "../../../../components/button";
import { NativeSelect } from "../../../../components/native-select";
import { stateBindingSchema } from "../../bindings/schema";
import {
  isQuantityField,
  pointer,
  stateFields,
} from "../../bindings/state-fields";
import { EditorLabel } from "../../editor/editor-label";
import { FieldSelect } from "../../editor/field-select";
import { TextField } from "../../editor/text-field";
import type { SensorChoice } from "../time-series/editor";
import { MAX_GAUGE_ROWS, gaugeListSchema, gaugeSchema } from "./schema";

const MIN_ROWS = 2;

type ListValue = z.infer<typeof gaugeListSchema>;
type Source = ListValue["rows"][number]["source"];

export const GaugeEditor = ({
  value,
  onChange,
}: {
  value: z.infer<typeof gaugeSchema>;
  onChange: (value: z.infer<typeof gaugeSchema>) => void;
}) => (
  <>
    <FieldSelect
      source={value.source}
      kind="scaled"
      onChange={(field) =>
        onChange({ ...value, source: { ...value.source, field } })
      }
    />
    <TextField
      label="Label"
      value={value.label ?? ""}
      optional
      schema={gaugeSchema.shape.label}
      errorMessage="Use at most 120 characters for the label."
      onChange={(label) => onChange({ ...value, label: label || undefined })}
    />
  </>
);

/** Whether the Entity's support declares the scale a field's catalog entry points to. */
const declaresScale = (choice: SensorChoice, path: string): boolean => {
  const reference = stateFields[choice.type]?.[path];
  if (!reference || !isQuantityField(reference) || !reference.quantity.scale) {
    return false;
  }
  if (choice.quantities?.[path]?.scale) {
    return true;
  }
  try {
    const declared = pointer(choice.support, reference.quantity.scale.path);
    return declared !== undefined && declared !== null;
  } catch {
    return false;
  }
};

/** A choice's first field that declares a scale, as a source the card can bind. */
const sourceFor = (choice: SensorChoice): Source | undefined => {
  const entry = Object.keys(stateFields[choice.type] ?? {}).find((path) =>
    declaresScale(choice, path)
  );
  return entry === undefined
    ? undefined
    : stateBindingSchema.parse({
        kind: "entity-state",
        entity_id: choice.id,
        entity_type: choice.type,
        field: entry || undefined,
      });
};

/** Entities that declare a scale and are not already a row. */
const candidatesFor = (value: ListValue, choices: SensorChoice[]) =>
  choices.filter((choice) => {
    const source = sourceFor(choice);
    return (
      source !== undefined &&
      !value.rows.some(
        (row) =>
          row.source.entity_id === choice.id &&
          (row.source.field ?? "") === (source.field ?? "")
      )
    );
  });

export const GaugeListEditor = ({
  value,
  choices,
  onChange,
}: {
  value: ListValue;
  choices: SensorChoice[];
  onChange: (value: ListValue) => void;
}) => {
  const rowSchema = gaugeListSchema.shape.rows.element;
  const row = (index: number, next: ListValue["rows"][number]) =>
    onChange({
      ...value,
      rows: value.rows.map((entry, i) => (i === index ? next : entry)),
    });
  return (
    <>
      <TextField
        label="Gauge list title"
        value={value.title}
        schema={gaugeListSchema.shape.title}
        errorMessage="Use 1–120 characters for the gauge list title."
        onChange={(title) => onChange({ ...value, title })}
      />
      {value.rows.map((item, index) => (
        <fieldset key={index}>
          <legend>Row {index + 1}</legend>
          <TextField
            label={`Row ${index + 1} label`}
            value={item.label ?? ""}
            placeholder={
              choices.find((choice) => choice.id === item.source.entity_id)
                ?.name ?? item.source.entity_id
            }
            optional
            schema={rowSchema.shape.label}
            errorMessage="Use at most 120 characters for the label."
            onChange={(label) =>
              row(index, { ...item, label: label || undefined })
            }
          />
          <FieldSelect
            source={item.source}
            kind="scaled"
            onChange={(field) =>
              row(index, { ...item, source: { ...item.source, field } })
            }
          />
          <Button
            variant="outline"
            size="touch"
            type="button"
            disabled={value.rows.length <= MIN_ROWS}
            onClick={() =>
              onChange({
                ...value,
                rows: value.rows.filter((_, i) => i !== index),
              })
            }
          >
            Remove row {index + 1}
          </Button>
        </fieldset>
      ))}
      <EditorLabel>
        Add reading
        <NativeSelect
          size="auto"
          value=""
          disabled={value.rows.length >= MAX_GAUGE_ROWS}
          onChange={(event) => {
            const choice = choices.find(
              (candidate) => candidate.id === event.target.value
            );
            const source = choice && sourceFor(choice);
            if (source) {
              onChange({ ...value, rows: [...value.rows, { source }] });
            }
          }}
        >
          <option value="">Choose a sensor with a scale…</option>
          {candidatesFor(value, choices).map((choice) => (
            <option key={choice.id} value={choice.id}>
              {choice.name}
            </option>
          ))}
        </NativeSelect>
      </EditorLabel>
    </>
  );
};
