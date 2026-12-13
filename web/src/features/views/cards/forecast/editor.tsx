import type { z } from "zod";

import { NumberInput } from "../../../../components/number-input";
import { Select } from "../../../../components/select";
import { EditorField } from "../../editor/editor-label";
import { TextField } from "../../editor/text-field";
import type { SensorChoice } from "../time-series/editor";
import { forecastSchema, forecastTypes } from "./schema";

type Value = z.infer<typeof forecastSchema>;
export const ForecastEditor = ({
  value,
  choices,
  onChange,
}: {
  value: Value;
  choices: SensorChoice[];
  onChange: (value: Value) => void;
}) => {
  const candidates = choices.filter(
    (choice) =>
      choice.type === forecastTypes.hourly ||
      choice.type === forecastTypes.daily
  );
  const missing = !candidates.some(
    (choice) => choice.id === value.source.entity_id
  );
  const isHourly = value.source.entity_type === forecastTypes.hourly;
  const min = isHourly ? 6 : 3;
  const max = isHourly ? 48 : 8;
  const options = candidates.map((choice) => ({
    value: choice.id,
    label: choice.device_name
      ? `${choice.name} · ${choice.device_name}`
      : choice.name,
  }));
  if (missing) {
    options.unshift({
      value: value.source.entity_id,
      label: `Existing forecast · ${value.source.entity_id}`,
    });
  }
  return (
    <>
      <TextField
        label="Label"
        value={value.label ?? ""}
        optional
        schema={forecastSchema.options[0].shape.label}
        errorMessage="Use at most 120 characters for the label."
        onChange={(label) => onChange({ ...value, label: label || undefined })}
      />
      <EditorField label="Forecast Entity">
        <Select
          size="auto"
          value={value.source.entity_id}
          onValueChange={(selection) => {
            const selected = candidates.find(
              (choice) => choice.id === selection
            );
            if (!selected) {
              return;
            }
            const entity_type =
              selected.type === forecastTypes.hourly
                ? forecastTypes.hourly
                : forecastTypes.daily;
            const periods =
              value.periods !== undefined &&
              (value.periods < (entity_type === forecastTypes.hourly ? 6 : 3) ||
                value.periods > (entity_type === forecastTypes.hourly ? 48 : 8))
                ? undefined
                : value.periods;
            if (entity_type === forecastTypes.hourly) {
              onChange({
                label: value.label,
                periods,
                source: {
                  kind: "entity-state",
                  entity_id: selected.id,
                  entity_type: forecastTypes.hourly,
                },
              });
            } else {
              onChange({
                label: value.label,
                periods,
                source: {
                  kind: "entity-state",
                  entity_id: selected.id,
                  entity_type: forecastTypes.daily,
                },
              });
            }
          }}
          options={options}
        />
      </EditorField>
      <EditorField label={isHourly ? "Hours" : "Days"}>
        <NumberInput
          size="auto"
          min={min}
          max={max}
          placeholder={isHourly ? "24" : "8"}
          value={value.periods ?? null}
          onValueChange={(periods) =>
            onChange({ ...value, periods: periods ?? undefined })
          }
        />
      </EditorField>
    </>
  );
};
