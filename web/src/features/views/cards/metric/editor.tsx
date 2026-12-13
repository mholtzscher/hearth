import type { z } from "zod";

import { Checkbox } from "../../../../components/checkbox";
import { Select } from "../../../../components/select";
import { seriesWindows } from "../../bindings/schema";
import { quantityField } from "../../bindings/state-fields";
import type { SeriesWindow } from "../../bindings/types";
import { EditorField, EditorLabel } from "../../editor/editor-label";
import { FieldSelect } from "../../editor/field-select";
import { TextField } from "../../editor/text-field";
import { metricSchema } from "./schema";

export const MetricEditor = ({
  value,
  onChange,
}: {
  value: z.infer<typeof metricSchema>;
  onChange: (value: z.infer<typeof metricSchema>) => void;
}) => (
  <>
    <FieldSelect
      source={value.source}
      onChange={(field) => {
        const source = { ...value.source, field };
        onChange({
          ...value,
          source,
          range: quantityField(source)?.quantity.range
            ? value.range
            : undefined,
        });
      }}
    />
    <TextField
      label="Label"
      value={value.label ?? ""}
      optional
      schema={metricSchema.shape.label}
      errorMessage="Use at most 120 characters for the label."
      onChange={(label) => onChange({ ...value, label: label || undefined })}
    />
    <EditorField label="Trend">
      <Select
        size="auto"
        value={value.trend ?? ""}
        onValueChange={(selection) =>
          onChange({
            ...value,
            trend: selection ? (selection as SeriesWindow) : undefined,
          })
        }
        options={[
          { value: "", label: "No trend" },
          ...seriesWindows.map((window) => ({ value: window, label: window })),
        ]}
      />
    </EditorField>
    {quantityField(value.source)?.quantity.range && (
      <EditorLabel className="flex items-center gap-2">
        <Checkbox
          size="auto"
          checked={!!value.range}
          onCheckedChange={(checked) =>
            onChange({
              ...value,
              range: checked ? true : undefined,
            })
          }
        />
        Show range
      </EditorLabel>
    )}
  </>
);
