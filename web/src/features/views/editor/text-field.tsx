import { Field, FieldError, FieldLabel } from "@ui-sdk/react/field";
import type { z } from "zod";

import { Input } from "../../../components/input";
import { Textarea } from "../../../components/textarea";

/** Validate text with its catalog schema while retaining intermediate edits. */
export const TextField = ({
  label,
  value,
  onChange,
  schema,
  errorMessage,
  placeholder,
  multiline = false,
  optional = false,
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  schema: z.ZodType<string | undefined>;
  errorMessage: string;
  placeholder?: string;
  multiline?: boolean;
  optional?: boolean;
}) => {
  const invalid = !schema.safeParse(
    optional && value === "" ? undefined : value
  ).success;
  const input = { value, placeholder, onValueChange: onChange };
  return (
    <Field invalid={invalid}>
      <FieldLabel className="my-2 grid gap-[5px]">{label}</FieldLabel>
      {multiline ? <Textarea {...input} /> : <Input size="auto" {...input} />}
      {invalid && (
        <FieldError match className="text-destructive block">
          {errorMessage}
        </FieldError>
      )}
    </Field>
  );
};
