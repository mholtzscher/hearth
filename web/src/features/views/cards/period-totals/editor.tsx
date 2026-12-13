import type { z } from "zod";

import { SegmentedControl } from "../../../../components/segmented-control";
import { Select } from "../../../../components/select";
import { stateFields } from "../../bindings/state-fields";
import { EditorField } from "../../editor/editor-label";
import { TextField } from "../../editor/text-field";
import { WordsEditor } from "../state/editor";
import { periodTotalsPeriods, periodTotalsSchema } from "./schema";
import type { PeriodTotalsPeriod, PeriodTotalsStyle } from "./schema";

const periodNames: Record<PeriodTotalsPeriod, string> = {
  hour: "Last 24 hours, by hour",
  day: "Last 7 days, by day",
};
const styleNames: Record<PeriodTotalsStyle, string> = {
  columns: "Columns",
  ledger: "Ledger",
};

export const PeriodTotalsEditor = ({
  value,
  onChange,
}: {
  value: z.infer<typeof periodTotalsSchema>;
  onChange: (value: z.infer<typeof periodTotalsSchema>) => void;
}) => {
  const fields = Object.entries(
    stateFields[value.source.entity_type] ?? {}
  ).filter(([, field]) => field.value_type === "boolean");
  return (
    <>
      {fields.length > 1 && (
        <EditorField label="State field">
          <Select
            size="auto"
            value={value.source.field ?? ""}
            options={fields.map(([path]) => ({
              value: path,
              label: path || "State root",
            }))}
            onValueChange={(field) => {
              if (field !== null) {
                onChange({
                  ...value,
                  source: { ...value.source, field },
                  words: undefined,
                });
              }
            }}
          />
        </EditorField>
      )}
      <TextField
        label="Label"
        value={value.label ?? ""}
        optional
        schema={periodTotalsSchema.shape.label}
        errorMessage="Use at most 120 characters for the label."
        onChange={(label) => onChange({ ...value, label: label || undefined })}
      />
      <WordsEditor
        source={value.source}
        words={value.words}
        onChange={(words) => onChange({ ...value, words })}
      />
      <EditorField label="Period">
        <Select
          size="auto"
          value={value.period}
          options={periodTotalsPeriods.map((period) => ({
            value: period,
            label: periodNames[period],
          }))}
          onValueChange={(next) =>
            onChange({
              ...value,
              period: periodTotalsSchema.shape.period.parse(next),
            })
          }
        />
      </EditorField>
      <SegmentedControl
        label="Style"
        value={value.style}
        onValueChange={(style) => onChange({ ...value, style })}
        options={(Object.keys(styleNames) as PeriodTotalsStyle[]).map(
          (style) => ({ value: style, label: styleNames[style] })
        )}
      />
    </>
  );
};
