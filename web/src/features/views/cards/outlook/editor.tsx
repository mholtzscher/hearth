import type { z } from "zod";

import { NumberInput } from "../../../../components/number-input";
import { Select } from "../../../../components/select";
import { EditorField } from "../../editor/editor-label";
import { TextField } from "../../editor/text-field";
import type { SensorChoice } from "../time-series/editor";
import { outlookSchema, outlookType } from "./schema";

type Value = z.infer<typeof outlookSchema>;

/** Series selection is authored by the agent; edits here keep it for the same Entity. */
export const OutlookEditor = ({
  value,
  choices,
  onChange,
}: {
  value: Value;
  choices: SensorChoice[];
  onChange: (value: Value) => void;
}) => {
  const candidates = choices.filter((choice) => choice.type === outlookType);
  const missing = !candidates.some(
    (choice) => choice.id === value.source.entity_id
  );
  const options = candidates.map((choice) => ({
    value: choice.id,
    label: choice.device_name
      ? `${choice.name} · ${choice.device_name}`
      : choice.name,
  }));
  if (missing) {
    options.unshift({
      value: value.source.entity_id,
      label: `Existing outlook · ${value.source.entity_id}`,
    });
  }
  return (
    <>
      <TextField
        label="Label"
        value={value.label ?? ""}
        optional
        schema={outlookSchema.shape.label}
        errorMessage="Use at most 120 characters for the label."
        onChange={(label) => onChange({ ...value, label: label || undefined })}
      />
      <EditorField label="Outlook Entity">
        <Select
          size="auto"
          value={value.source.entity_id}
          onValueChange={(selection) => {
            if (selection === null) {
              return;
            }
            // Series keys belong to one Entity's support, so another Entity starts with all of its series.
            const { series: _series, ...rest } = value;
            onChange({
              ...rest,
              source: {
                kind: "entity-state",
                entity_id: selection,
                entity_type: outlookType,
              },
            });
          }}
          options={options}
        />
      </EditorField>
      <EditorField label="Days">
        <NumberInput
          size="auto"
          min={3}
          max={8}
          placeholder="All"
          value={value.periods ?? null}
          onValueChange={(periods) =>
            onChange({ ...value, periods: periods ?? undefined })
          }
        />
      </EditorField>
    </>
  );
};
