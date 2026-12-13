import type { z } from "zod";

import { Select } from "../../../../components/select";
import { seriesWindows } from "../../bindings/schema";
import { EditorField } from "../../editor/editor-label";
import { TextField } from "../../editor/text-field";
import type { SensorChoice } from "../time-series/editor";
import { SlotSelect } from "../weather/slot-select";
import { pressureSchema } from "./schema";

type Value = z.infer<typeof pressureSchema>;

export const PressureEditor = ({
  value,
  choices,
  onChange,
}: {
  value: Value;
  choices: SensorChoice[];
  onChange: (value: Value) => void;
}) => (
  <>
    <TextField
      label="Label"
      value={value.label ?? ""}
      optional
      schema={pressureSchema.shape.label}
      errorMessage="Use at most 120 characters for the label."
      onChange={(label) => onChange({ ...value, label: label || undefined })}
    />
    <SlotSelect
      label="Pressure"
      value={value.source}
      choices={choices}
      type="hearth.pressure/v1"
      onChange={(source) => source && onChange({ ...value, source })}
    />
    <EditorField label="Trend">
      <Select
        size="auto"
        value={value.trend ?? ""}
        options={[
          { value: "", label: "No trend" },
          ...seriesWindows.map((window) => ({ value: window, label: window })),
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
