import type { z } from "zod";

import { Button } from "../../../../components/button";
import { Checkbox } from "../../../../components/checkbox";
import { Select } from "../../../../components/select";
import { powerBindingSchema } from "../../bindings/schema";
import { EditorField, EditorLabel } from "../../editor/editor-label";
import { TextField } from "../../editor/text-field";
import type { SensorChoice } from "../time-series/editor";
import { toggleListSchema, MAX_TOGGLE_ROWS } from "./schema";

type Value = z.infer<typeof toggleListSchema>;

const source = (choice: SensorChoice) =>
  powerBindingSchema.parse({
    kind: "entity-state",
    entity_id: choice.id,
    entity_type: choice.type,
  });

export const ToggleListEditor = ({
  value,
  choices,
  onChange,
}: {
  value: Value;
  choices: SensorChoice[];
  onChange: (value: Value) => void;
}) => {
  const powers = choices.filter((choice) => choice.type === "hearth.power/v1");
  const baseLabel = (choice: SensorChoice) =>
    choice.device_name
      ? `${choice.device_name}${choice.device_id !== undefined && powers.filter((other) => other.device_id === choice.device_id).length > 1 ? ` · ${choice.name}` : ""}`
      : choice.name;
  const choiceLabel = (choice: SensorChoice) => {
    const label = baseLabel(choice);
    return label.length > 120 ||
      powers.some(
        (other) => other.id !== choice.id && baseLabel(other) === label
      )
      ? `${label.slice(0, 120 - choice.id.length - 3)} · ${choice.id}`
      : label;
  };
  const available = powers.filter(
    (choice) => !value.rows.some((row) => row.source.entity_id === choice.id)
  );
  const powerOption = (choice: SensorChoice) => ({
    value: choice.id,
    label: choiceLabel(choice),
  });
  const rowOptions = (id: string) => {
    const options = powers
      .filter((choice) => choice.id === id || available.includes(choice))
      .map(powerOption);
    if (!powers.some((choice) => choice.id === id)) {
      options.unshift({ value: id, label: `Existing source · ${id}` });
    }
    return options;
  };
  const updateRow = (index: number, row: Value["rows"][number]) => {
    onChange({
      ...value,
      rows: value.rows.map((entry, i) => (i === index ? row : entry)),
    });
  };
  return (
    <>
      <TextField
        label="List title"
        value={value.title}
        schema={toggleListSchema.shape.title}
        errorMessage="Use 1–120 characters for the list title."
        onChange={(title) => onChange({ ...value, title })}
      />
      <EditorLabel className="flex items-center gap-2">
        <Checkbox
          size="auto"
          checked={value.all_off ?? false}
          onCheckedChange={(checked) =>
            onChange({
              ...value,
              all_off: checked ? true : undefined,
            })
          }
        />
        Offer Turn all off
      </EditorLabel>
      {value.rows.map((row, index) => (
        <fieldset key={row.source.entity_id}>
          <legend>Row {index + 1}</legend>
          <TextField
            label={`Row ${index + 1} label`}
            value={row.label ?? ""}
            optional
            schema={toggleListSchema.shape.rows.element.shape.label}
            errorMessage="Use at most 120 characters for the row label."
            onChange={(label) =>
              updateRow(index, { ...row, label: label || undefined })
            }
          />
          <EditorField label="Power source">
            <Select
              size="auto"
              value={row.source.entity_id}
              onValueChange={(selection) => {
                const choice = powers.find(
                  (candidate) => candidate.id === selection
                );
                if (choice) {
                  updateRow(index, {
                    ...row,
                    source: source(choice),
                    label: choiceLabel(choice),
                  });
                }
              }}
              options={rowOptions(row.source.entity_id)}
            />
          </EditorField>
          <Button
            variant="outline"
            size="touch"
            type="button"
            disabled={index === 0}
            onClick={() => {
              const rows = [...value.rows];
              [rows[index - 1], rows[index]] = [rows[index], rows[index - 1]];
              onChange({ ...value, rows });
            }}
          >
            Move row {index + 1} up
          </Button>
          <Button
            variant="outline"
            size="touch"
            type="button"
            disabled={value.rows.length === 1}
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
      <EditorField label="Add switch">
        <Select
          size="auto"
          value=""
          disabled={value.rows.length >= MAX_TOGGLE_ROWS}
          onValueChange={(selection) => {
            const choice = available.find(
              (candidate) => candidate.id === selection
            );
            if (choice) {
              onChange({
                ...value,
                rows: [
                  ...value.rows,
                  { source: source(choice), label: choiceLabel(choice) },
                ],
              });
            }
          }}
          options={[
            { value: "", label: "Choose a power Entity…" },
            ...available.map(powerOption),
          ]}
        />
      </EditorField>
    </>
  );
};
