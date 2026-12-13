import type { z } from "zod";

import { Button } from "../../../../components/button";
import { Select } from "../../../../components/select";
import type { Quantity } from "../../bindings/quantity";
import { quantityAxis } from "../../bindings/state-fields";
import type { SeriesWindow } from "../../bindings/types";
import { EditorField } from "../../editor/editor-label";
import { FieldSelect } from "../../editor/field-select";
import { TextField } from "../../editor/text-field";
import { timeSeriesSchema } from "./schema";

const windows: [SeriesWindow, string][] = [
  ["1h", "Last hour"],
  ["6h", "Last 6 hours"],
  ["24h", "Last 24 hours"],
  ["7d", "Last 7 days"],
];
export interface SensorChoice {
  id: string;
  name: string;
  type: string;
  support?: unknown;
  quantities?: Record<string, Quantity>;
  device_id?: string;
  device_name?: string;
}
export const TimeSeriesEditor = ({
  value,
  choices,
  onChange,
}: {
  value: z.infer<typeof timeSeriesSchema>;
  choices: SensorChoice[];
  onChange: (value: z.infer<typeof timeSeriesSchema>) => void;
}) => {
  const { window } = value.series[0].source;
  const chartType = value.series[0].source.entity_type;
  const chartSource = value.series[0].source;
  const selected = choices.find(
    (choice) => choice.id === chartSource.entity_id
  );
  const path = chartSource.field ?? "";
  const deliveredUnit = selected?.quantities?.[path]?.unit;
  const candidates = choices.filter((choice) => {
    if (
      choice.type !== chartType ||
      value.series.some((item) => item.source.entity_id === choice.id) ||
      !deliveredUnit ||
      choice.quantities?.[path]?.unit !== deliveredUnit
    ) {
      return false;
    }
    try {
      return (
        quantityAxis(chartSource, selected?.support) ===
        quantityAxis(chartSource, choice.support)
      );
    } catch {
      return false;
    }
  });
  // Series that share a type and field change field together. A chart that
  // mixes them, such as a thermostat's target and room temperature, edits each
  // series' field on its own, or one change would make two series identical.
  const uniform = value.series.every(
    (item) =>
      item.source.entity_type === chartType &&
      (item.source.field ?? "") === path
  );
  return (
    <>
      {uniform && (
        <FieldSelect
          source={chartSource}
          onChange={(field) =>
            onChange({
              ...value,
              series: value.series.map((item) => ({
                ...item,
                source: { ...item.source, field },
              })),
            })
          }
        />
      )}
      <TextField
        label="Chart title"
        value={value.title}
        schema={timeSeriesSchema.shape.title}
        errorMessage="Use 1–120 characters for the chart title."
        onChange={(title) => onChange({ ...value, title })}
      />
      <EditorField label="Time window">
        <Select
          size="auto"
          value={value.compare ?? window}
          onValueChange={(selection) => {
            if (selection === null) {
              return;
            }
            // Comparing with the usual range is a 24-hour, single-series chart.
            const typical = selection === "typical";
            const next = typical ? "24h" : (selection as SeriesWindow);
            onChange({
              ...value,
              compare: typical ? "typical" : undefined,
              series: value.series.map((item) => ({
                ...item,
                source: { ...item.source, window: next },
              })),
            });
          }}
          options={[
            ...windows.map(([windowValue, label]) => ({
              value: windowValue,
              label,
            })),
            {
              value: "typical",
              label: "Today against the last 7 days",
              disabled: value.series.length !== 1,
            },
          ]}
        />
      </EditorField>
      <fieldset>
        <legend>Series</legend>
        {value.series.map((item, index) => (
          <div key={`${item.source.entity_id}:${item.source.field ?? ""}`}>
            <TextField
              label={`Series ${index + 1} label`}
              value={item.label ?? ""}
              placeholder={
                choices.find((choice) => choice.id === item.source.entity_id)
                  ?.name ?? item.source.entity_id
              }
              optional
              schema={timeSeriesSchema.shape.series.element.shape.label}
              errorMessage="Use at most 120 characters for the series label."
              onChange={(label) =>
                onChange({
                  ...value,
                  series: value.series.map((entry, i) =>
                    i === index
                      ? { ...entry, label: label || undefined }
                      : entry
                  ),
                })
              }
            />
            {!uniform && (
              <FieldSelect
                source={item.source}
                onChange={(field) =>
                  onChange({
                    ...value,
                    series: value.series.map((entry, i) =>
                      i === index
                        ? { ...entry, source: { ...entry.source, field } }
                        : entry
                    ),
                  })
                }
              />
            )}
            <Button
              variant="outline"
              size="touch"
              type="button"
              disabled={value.series.length === 1}
              onClick={() =>
                onChange({
                  ...value,
                  series: value.series.filter((_, i) => i !== index),
                })
              }
            >
              Remove series {index + 1}
            </Button>
          </div>
        ))}
        <EditorField label="Add sensor">
          <Select
            size="auto"
            value=""
            disabled={value.series.length >= 8 || value.compare !== undefined}
            onValueChange={(selection) => {
              if (selection) {
                onChange({
                  ...value,
                  series: [
                    ...value.series,
                    {
                      source: {
                        ...chartSource,
                        entity_id: selection,
                        window,
                      },
                    },
                  ],
                });
              }
            }}
            options={[
              { value: "", label: "Choose a compatible sensor…" },
              ...candidates.map((choice) => ({
                value: choice.id,
                label: choice.name,
              })),
            ]}
          />
        </EditorField>
      </fieldset>
    </>
  );
};
