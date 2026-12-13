import type { z } from "zod";

import { Select } from "../../../../components/select";
import { stateFields } from "../../bindings/state-fields";
import { EditorField } from "../../editor/editor-label";
import { TextField } from "../../editor/text-field";
import { WordsEditor } from "../state/editor";
import { weekPatternSchema } from "./schema";

export const WeekPatternEditor = ({
  value,
  onChange,
}: {
  value: z.infer<typeof weekPatternSchema>;
  onChange: (value: z.infer<typeof weekPatternSchema>) => void;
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
        schema={weekPatternSchema.shape.label}
        errorMessage="Use at most 120 characters for the label."
        onChange={(label) => onChange({ ...value, label: label || undefined })}
      />
      <WordsEditor
        source={value.source}
        words={value.words}
        onChange={(words) => onChange({ ...value, words })}
      />
    </>
  );
};
