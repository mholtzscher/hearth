import { Checkbox } from "../../../../components/checkbox";
import { Select } from "../../../../components/select";
import { EditorField, EditorLabel } from "../../editor/editor-label";
import { sourceOptions } from "../../editor/field-select";
import { TextField } from "../../editor/text-field";
import type { SensorChoice } from "../time-series/editor";
import { confirmsOpen, coverSchema } from "./schema";
import type { CoverProps } from "./schema";

export const CoverEditor = ({
  value,
  choices,
  onChange,
}: {
  value: CoverProps;
  choices: SensorChoice[];
  onChange: (value: CoverProps) => void;
}) => {
  const covers = choices.filter((choice) => choice.type === "hearth.cover/v1");
  return (
    <>
      <TextField
        label="Card label"
        value={value.label ?? ""}
        optional
        schema={coverSchema.shape.label}
        errorMessage="Use at most 120 characters for the card label."
        onChange={(label) => onChange({ ...value, label: label || undefined })}
      />
      <EditorField label="Layout">
        <Select
          size="auto"
          value={value.layout}
          onValueChange={(selection) => {
            if (selection !== null) {
              onChange({
                ...value,
                layout: selection as CoverProps["layout"],
              });
            }
          }}
          options={[
            { value: "card", label: "Card" },
            { value: "tile", label: "Tile" },
          ]}
        />
      </EditorField>
      <EditorField label="Cover">
        <Select
          size="auto"
          value={value.source.entity_id}
          onValueChange={(selection) => {
            const selected = covers.find((choice) => choice.id === selection);
            if (selected) {
              onChange({
                ...value,
                source: {
                  kind: "entity-state",
                  entity_id: selected.id,
                  entity_type: "hearth.cover/v1",
                },
              });
            }
          }}
          options={sourceOptions(covers, value.source.entity_id)}
        />
      </EditorField>
      <EditorLabel className="flex items-center gap-2">
        <Checkbox
          size="auto"
          checked={confirmsOpen(value)}
          onCheckedChange={(checked) =>
            onChange({
              ...value,
              confirm_open: checked ? undefined : false,
            })
          }
        />
        Ask before opening
      </EditorLabel>
    </>
  );
};
