import type { z } from "zod";

import { Input } from "../../../../components/input";
import { NativeSelect } from "../../../../components/native-select";
import { EditorLabel } from "../../editor/editor-label";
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
      <EditorLabel>
        Outlook Entity
        <NativeSelect
          size="auto"
          value={value.source.entity_id}
          onChange={(event) => {
            // Series keys belong to one Entity's support, so another Entity starts with all of its series.
            const { series: _series, ...rest } = value;
            onChange({
              ...rest,
              source: {
                kind: "entity-state",
                entity_id: event.target.value,
                entity_type: outlookType,
              },
            });
          }}
        >
          {missing && (
            <option value={value.source.entity_id}>
              Existing outlook · {value.source.entity_id}
            </option>
          )}
          {candidates.map((choice) => (
            <option key={choice.id} value={choice.id}>
              {choice.name}
              {choice.device_name ? ` · ${choice.device_name}` : ""}
            </option>
          ))}
        </NativeSelect>
      </EditorLabel>
      <EditorLabel>
        Days
        <Input
          size="auto"
          type="number"
          min={3}
          max={8}
          placeholder="All"
          value={value.periods ?? ""}
          onChange={(event) =>
            onChange({
              ...value,
              periods:
                event.target.value === ""
                  ? undefined
                  : Number(event.target.value),
            })
          }
        />
      </EditorLabel>
    </>
  );
};
