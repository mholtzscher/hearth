import { Select } from "../../../../components/select";
import type { SelectOption } from "../../../../components/select";
import { quantityField, resolveQuantity } from "../../bindings/state-fields";
import { EditorField } from "../../editor/editor-label";
import { TextField } from "../../editor/text-field";
import type { SensorChoice } from "../time-series/editor";
import { choicesOf } from "./choices";
import { airPurifierSchema } from "./schema";
import type { AirPurifierProps, AirPurifierRole } from "./schema";

const labels: Record<AirPurifierRole, string> = {
  power: "Power",
  pm25: "PM2.5",
  filter_life: "Filter life",
  mode: "Mode",
  fan_level: "Fan level",
  display: "Display",
  child_lock: "Child lock",
};
const roles: AirPurifierRole[] = [
  "power",
  "pm25",
  "filter_life",
  "mode",
  "fan_level",
  "display",
  "child_lock",
];
const levels = (choices: string[]) =>
  choices.length >= 2 &&
  choices.length <= 10 &&
  choices.every((choice, i) => choice === String(i + 1));
const clearUnrelatedRole = (next: AirPurifierProps, role: AirPurifierRole) => {
  if (role === "pm25") {
    next.pm25 = { ...next.pm25, entity_id: "" };
    return;
  }
  switch (role) {
    case "mode": {
      delete next.mode;
      break;
    }
    case "fan_level": {
      delete next.fan_level;
      break;
    }
    case "display": {
      delete next.display;
      break;
    }
    case "child_lock": {
      delete next.child_lock;
      break;
    }
    default: {
      break;
    }
  }
};

const compatible = (role: AirPurifierRole, choice: SensorChoice): boolean => {
  if (role === "power" || role === "display" || role === "child_lock") {
    return choice.type === "hearth.power/v1";
  }
  if (role === "mode" || role === "fan_level") {
    const options = choicesOf(choice.support);
    return (
      choice.type === "hearth.enumsetting/v1" &&
      (role === "fan_level"
        ? levels(options)
        : options.length >= 2 && options.length <= 5 && !levels(options))
    );
  }
  if (choice.type !== "hearth.numericsensor/v1") {
    return false;
  }
  const field = quantityField({
    entity_id: choice.id,
    entity_type: choice.type,
  });
  try {
    return (
      !!field &&
      resolveQuantity(field, choice.support).unit ===
        (role === "pm25" ? "µg/m³" : "%")
    );
  } catch {
    return false;
  }
};

export const AirPurifierEditor = ({
  value,
  choices,
  onChange,
}: {
  value: AirPurifierProps;
  choices: SensorChoice[];
  onChange: (value: AirPurifierProps) => void;
}) => {
  const deviceId = choices.find(
    (choice) => choice.id === value.power.entity_id
  )?.device_id;
  return (
    <>
      <TextField
        label="Card label"
        value={value.label ?? ""}
        optional
        schema={airPurifierSchema.shape.label}
        errorMessage="Use at most 120 characters for the card label."
        onChange={(label) => onChange({ ...value, label: label || undefined })}
      />
      <EditorField label="Layout">
        <Select
          size="auto"
          value={value.layout}
          options={[
            { value: "card", label: "Card" },
            { value: "tile", label: "Tile" },
          ]}
          onValueChange={(next) =>
            onChange({
              ...value,
              layout: airPurifierSchema.shape.layout.parse(next),
            })
          }
        />
      </EditorField>
      {roles.map((role) => {
        const current = value[role];
        const used = new Set(
          roles
            .filter((other) => other !== role)
            .map((other) => value[other]?.entity_id)
        );
        const candidates = choices.filter(
          (choice) =>
            compatible(role, choice) &&
            (role === "power" ||
              (deviceId !== undefined && choice.device_id === deviceId)) &&
            !used.has(choice.id)
        );
        const missing =
          current &&
          !candidates.some((choice) => choice.id === current.entity_id);
        const options: SelectOption[] = [];
        if (role !== "power" && role !== "pm25") {
          options.push({ value: "", label: "None" });
        }
        if (role === "pm25" && !current?.entity_id) {
          options.push({ value: "", label: "Choose a sensor…" });
        }
        if (missing && current.entity_id) {
          options.push({
            value: current.entity_id,
            label: `Existing source · ${current.entity_id}`,
          });
        }
        for (const choice of candidates) {
          const device = choice.device_name ? `${choice.device_name} · ` : "";
          options.push({ value: choice.id, label: `${device}${choice.name}` });
        }
        return (
          <EditorField key={role} label={labels[role]}>
            <Select
              size="auto"
              value={current?.entity_id ?? ""}
              options={options}
              onValueChange={(id) => {
                const selected = candidates.find((choice) => choice.id === id);
                if (!selected) {
                  if (role !== "power" && role !== "pm25") {
                    onChange({ ...value, [role]: undefined });
                  }
                  return;
                }
                const source = {
                  kind: "entity-state",
                  entity_id: selected.id,
                  entity_type: selected.type,
                };
                if (role === "power") {
                  const next: AirPurifierProps = {
                    ...value,
                    power: {
                      kind: "entity-state",
                      entity_id: selected.id,
                      entity_type: "hearth.power/v1",
                    },
                  };
                  if (
                    deviceId !== undefined &&
                    selected.device_id !== deviceId
                  ) {
                    for (const other of roles.filter(
                      (item) => item !== "power"
                    )) {
                      const old = value[other];
                      if (
                        old &&
                        choices.find((choice) => choice.id === old.entity_id)
                          ?.device_id !== selected.device_id
                      ) {
                        clearUnrelatedRole(next, other);
                      }
                    }
                  }
                  onChange(next);
                } else {
                  onChange({ ...value, [role]: source });
                }
              }}
            />
          </EditorField>
        );
      })}
      {deviceId === undefined && (
        <p>
          Device information is unavailable. Existing source selections are
          preserved.
        </p>
      )}
    </>
  );
};
