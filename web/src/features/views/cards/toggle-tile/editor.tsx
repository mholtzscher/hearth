import type { z } from "zod";

import { Select } from "../../../../components/select";
import { stateBindingSchema } from "../../bindings/schema";
import {
  isQuantityField,
  resolveQuantity,
  stateFields,
} from "../../bindings/state-fields";
import type { EntitySource, SeriesWindow } from "../../bindings/types";
import { EditorField } from "../../editor/editor-label";
import { TextField } from "../../editor/text-field";
import type { SensorChoice } from "../time-series/editor";
import { toggleTileSchema } from "./schema";

const sourceKey = (source: EntitySource) =>
  `${source.entity_id}:${source.field ?? ""}`;
type Value = z.infer<typeof toggleTileSchema>;

/** A single source selection feeds both the displayed number and its history. */
export const ToggleTileEditor = ({
  value,
  choices,
  onChange,
}: {
  value: Value;
  choices: SensorChoice[];
  onChange: (value: Value) => void;
}) => {
  const deviceId = choices.find(
    (choice) => choice.id === value.source.entity_id
  )?.device_id;
  const candidates = choices
    .filter((choice) => deviceId !== undefined && choice.device_id === deviceId)
    .flatMap((choice) =>
      Object.entries(stateFields[choice.type] ?? {}).flatMap(
        ([field, descriptor]) => {
          if (!isQuantityField(descriptor)) {
            return [];
          }
          try {
            const { unit } = resolveQuantity(descriptor, choice.support);
            const source = stateBindingSchema.parse({
              kind: "entity-state",
              entity_id: choice.id,
              entity_type: choice.type,
              field,
            });
            return [
              {
                source,
                label: `${choice.name}${field ? ` · ${field}` : ""} (${unit})`,
              },
            ];
          } catch {
            return [];
          }
        }
      )
    );
  const metricKey = value.metric ? sourceKey(value.metric.source) : "";
  const detailKey = value.metric?.detail
    ? sourceKey(value.metric.detail.source)
    : "";
  const { metric } = value;
  const detail = metric?.detail;
  const options = (existing?: EntitySource) => {
    const readings = candidates.map(({ source, label }) => ({
      value: sourceKey(source),
      label,
    }));
    if (
      existing &&
      !readings.some((reading) => reading.value === sourceKey(existing))
    ) {
      readings.unshift({
        value: sourceKey(existing),
        label: `Existing source · ${existing.entity_id}${existing.field ?? ""}`,
      });
    }
    return [{ value: "", label: "None" }, ...readings];
  };
  return (
    <>
      <TextField
        label="Tile label"
        value={value.label ?? ""}
        optional
        schema={toggleTileSchema.shape.label}
        errorMessage="Use at most 120 characters for the tile label."
        onChange={(label) => onChange({ ...value, label: label || undefined })}
      />
      <p>
        The tile switches this power Entity. Its reading and surface show
        observed State.
      </p>
      <EditorField label="Sparkline source">
        <Select
          size="auto"
          value={metricKey}
          onValueChange={(selection) => {
            if (!selection) {
              onChange({ ...value, metric: undefined });
              return;
            }
            const selected = candidates.find(
              (candidate) => sourceKey(candidate.source) === selection
            );
            if (selected) {
              onChange({
                ...value,
                metric: {
                  source: selected.source,
                  window: metric?.window ?? "24h",
                  detail: metric?.detail,
                },
              });
            }
          }}
          options={options(metric?.source)}
        />
      </EditorField>
      <p>
        Choose a numeric field from the same Device. The displayed value and
        sparkline always share this source; nothing changes automatically on
        refresh.
      </p>
      {deviceId === undefined && (
        <p>
          Device information is unavailable. Existing source selections are
          preserved.
        </p>
      )}
      {metric && (
        <>
          <EditorField label="Sparkline window">
            <Select
              size="auto"
              value={metric.window}
              onValueChange={(selection) => {
                if (selection !== null) {
                  onChange({
                    ...value,
                    metric: {
                      ...metric,
                      window: selection as SeriesWindow,
                    },
                  });
                }
              }}
              options={[
                { value: "1h", label: "Last hour" },
                { value: "6h", label: "Last 6 hours" },
                { value: "24h", label: "Last 24 hours" },
                { value: "7d", label: "Last 7 days" },
              ]}
            />
          </EditorField>
          <EditorField label="Additional reading">
            <Select
              size="auto"
              value={detailKey}
              onValueChange={(selection) => {
                if (!selection) {
                  onChange({
                    ...value,
                    metric: { ...metric, detail: undefined },
                  });
                  return;
                }
                const selected = candidates.find(
                  (candidate) => sourceKey(candidate.source) === selection
                );
                if (selected) {
                  onChange({
                    ...value,
                    metric: {
                      ...metric,
                      detail: {
                        source: selected.source,
                        label: detail?.label,
                      },
                    },
                  });
                }
              }}
              options={options(detail?.source)}
            />
          </EditorField>
          {detail && (
            <TextField
              label="Additional reading label"
              value={detail.label ?? ""}
              optional
              schema={
                toggleTileSchema.shape.metric.unwrap().shape.detail.unwrap()
                  .shape.label
              }
              errorMessage="Use at most 120 characters for the additional reading label."
              onChange={(label) =>
                onChange({
                  ...value,
                  metric: {
                    ...metric,
                    detail: {
                      ...detail,
                      label: label || undefined,
                    },
                  },
                })
              }
            />
          )}
        </>
      )}
    </>
  );
};
