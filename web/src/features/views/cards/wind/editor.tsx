import type { z } from "zod";

import { Select } from "../../../../components/select";
import { seriesWindows } from "../../bindings/schema";
import { EditorField } from "../../editor/editor-label";
import { TextField } from "../../editor/text-field";
import type { SensorChoice } from "../time-series/editor";
import { sensorUnits } from "../weather/schema";
import { SlotSelect } from "../weather/slot-select";
import { windSchema } from "./schema";

type Value = z.infer<typeof windSchema>;

export const WindEditor = ({
  value,
  choices,
  onChange,
}: {
  value: Value;
  choices: SensorChoice[];
  onChange: (value: Value) => void;
}) => {
  const speed = { choices, type: "hearth.speed/v1" as const };
  return (
    <>
      <TextField
        label="Label"
        value={value.label ?? ""}
        optional
        schema={windSchema.shape.label}
        errorMessage="Use at most 120 characters for the label."
        onChange={(label) => onChange({ ...value, label: label || undefined })}
      />
      <SlotSelect
        label="Wind speed"
        value={value.speed}
        {...speed}
        onChange={(source) => source && onChange({ ...value, speed: source })}
      />
      <SlotSelect
        label="Gusts"
        optional
        value={value.gust}
        {...speed}
        onChange={(gust) => onChange({ ...value, gust })}
      />
      <SlotSelect
        label="Wind direction"
        optional
        value={value.direction}
        choices={choices}
        type="hearth.numericsensor/v1"
        unit={sensorUnits.direction}
        onChange={(direction) => onChange({ ...value, direction })}
      />
      <SlotSelect
        label="Today's max gust"
        optional
        value={value.max_gust}
        {...speed}
        onChange={(max_gust) => onChange({ ...value, max_gust })}
      />
      <EditorField label="Trend">
        <Select
          size="auto"
          value={value.trend ?? ""}
          options={[
            { value: "", label: "No trend" },
            ...seriesWindows.map((window) => ({
              value: window,
              label: window,
            })),
          ]}
          onValueChange={(next) =>
            onChange({
              ...value,
              trend: seriesWindows.find((window) => window === next),
            })
          }
        />
      </EditorField>
    </>
  );
};
