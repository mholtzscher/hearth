import { Select } from "../../../components/select";
import type { SelectOption } from "../../../components/select";
import {
  isQuantityField,
  isTextField,
  stateFields,
} from "../bindings/state-fields";
import type { NumericSource } from "../bindings/types";
import type { SensorChoice } from "../cards/time-series/editor";
import { EditorField } from "./editor-label";

export const sourceOptions = (
  choices: readonly SensorChoice[],
  entityId: string
): SelectOption[] => {
  const options = choices.map((choice) => ({
    value: choice.id,
    label: choice.device_name
      ? `${choice.device_name} · ${choice.name}`
      : choice.name,
  }));
  if (entityId && !options.some((option) => option.value === entityId)) {
    options.unshift({
      value: entityId,
      label: `Existing source · ${entityId}`,
    });
  }
  return options;
};

export const FieldSelect = ({
  source,
  onChange,
  kind = "numeric",
}: {
  source: NumericSource;
  onChange: (field: string) => void;
  kind?: "numeric" | "scaled" | "text" | "all";
}) => {
  const fields = Object.entries(stateFields[source.entity_type] ?? {}).filter(
    ([, field]) =>
      kind === "all" ||
      (kind === "text" && isTextField(field)) ||
      (kind === "scaled" &&
        isQuantityField(field) &&
        field.quantity.scale !== undefined) ||
      (kind === "numeric" && isQuantityField(field))
  );
  if (fields.length < 2) {
    return null;
  }
  return (
    <EditorField label="State field">
      <Select
        size="auto"
        value={source.field ?? ""}
        options={fields.map(([path]) => ({
          value: path,
          label: path || "State root",
        }))}
        onValueChange={(field) => {
          if (field !== null) {
            onChange(field);
          }
        }}
      />
    </EditorField>
  );
};
