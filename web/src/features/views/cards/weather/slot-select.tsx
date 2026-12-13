import { Select } from "../../../../components/select";
import type { SelectOption } from "../../../../components/select";
import { quantityField, resolveQuantity } from "../../bindings/state-fields";
import { EditorField } from "../../editor/editor-label";
import type { SensorChoice } from "../time-series/editor";

/**
 * Picks the Entity for one weather slot: Entities of the slot's type, and for
 * generic numeric sensors only those whose stored unit matches. An existing
 * selection stays listed when discovery doesn't return it.
 */
interface Source<T extends string> {
  kind: "entity-state";
  entity_id: string;
  entity_type: T;
  field?: "";
}

export const SlotSelect = <T extends string>({
  label,
  value,
  choices,
  type,
  unit,
  optional = false,
  onChange,
}: {
  label: string;
  value?: Source<T>;
  choices: SensorChoice[];
  type: T;
  unit?: string;
  optional?: boolean;
  onChange: (source: Source<T> | undefined) => void;
}) => {
  const candidates = choices.filter((choice) => {
    if (choice.type !== type) {
      return false;
    }
    if (!unit) {
      return true;
    }
    const field = quantityField({ entity_id: choice.id, entity_type: type });
    try {
      return !!field && resolveQuantity(field, choice.support).unit === unit;
    } catch {
      return false;
    }
  });
  const missing =
    value && !candidates.some((choice) => choice.id === value.entity_id);
  const options: SelectOption[] = [];
  if (optional || !value) {
    options.push({ value: "", label: optional ? "None" : "Choose a sensor…" });
  }
  if (missing && (!optional || value.entity_id)) {
    options.push({
      value: value.entity_id,
      label: `Existing sensor · ${value.entity_id}`,
    });
  }
  for (const choice of candidates) {
    const device = choice.device_name ? ` · ${choice.device_name}` : "";
    const suffix = unit ? ` (${unit})` : "";
    options.push({
      value: choice.id,
      label: `${choice.name}${device}${suffix}`,
    });
  }
  return (
    <EditorField label={label}>
      <Select
        size="auto"
        value={value?.entity_id ?? ""}
        options={options}
        onValueChange={(id) => {
          onChange(
            id
              ? { kind: "entity-state", entity_id: id, entity_type: type }
              : undefined
          );
        }}
      />
    </EditorField>
  );
};
