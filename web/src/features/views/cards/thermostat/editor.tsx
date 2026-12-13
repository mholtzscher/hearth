import { Select } from "../../../../components/select";
import { EditorField } from "../../editor/editor-label";
import { sourceOptions } from "../../editor/field-select";
import { TextField } from "../../editor/text-field";
import type { SensorChoice } from "../time-series/editor";
import { thermostatSchema } from "./schema";
import type { ThermostatProps } from "./schema";

/** The Thermostat card's label and its one hearth.thermostat/v1 source. */
export const ThermostatEditor = ({
  value,
  choices,
  onChange,
}: {
  value: ThermostatProps;
  choices: SensorChoice[];
  onChange: (value: ThermostatProps) => void;
}) => {
  const thermostats = choices.filter(
    (choice) => choice.type === "hearth.thermostat/v1"
  );
  return (
    <>
      <TextField
        label="Card label"
        value={value.label ?? ""}
        optional
        schema={thermostatSchema.shape.label}
        errorMessage="Use at most 120 characters for the card label."
        onChange={(label) => onChange({ ...value, label: label || undefined })}
      />
      <EditorField label="Thermostat">
        <Select
          size="auto"
          value={value.source.entity_id}
          options={sourceOptions(thermostats, value.source.entity_id)}
          onValueChange={(id) => {
            const selected = thermostats.find((choice) => choice.id === id);
            if (selected) {
              onChange({
                ...value,
                source: {
                  kind: "entity-state",
                  entity_id: selected.id,
                  entity_type: "hearth.thermostat/v1",
                },
              });
            }
          }}
        />
      </EditorField>
    </>
  );
};
