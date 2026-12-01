import { NativeSelect } from "../../../components/native-select";
import {
  isQuantityField,
  isTextField,
  stateFields,
} from "../bindings/state-fields";
import type { NumericSource } from "../bindings/types";
import { EditorLabel } from "./editor-label";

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
    <EditorLabel>
      State field
      <NativeSelect
        size="auto"
        value={source.field ?? ""}
        onChange={(event) => onChange(event.target.value)}
      >
        {fields.map(([path]) => (
          <option key={path} value={path}>
            {path || "State root"}
          </option>
        ))}
      </NativeSelect>
    </EditorLabel>
  );
};
