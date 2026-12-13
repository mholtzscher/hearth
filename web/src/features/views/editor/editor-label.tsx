import { Field, FieldLabel } from "@ui-sdk/react/field";
import type { ComponentProps, ReactNode } from "react";

import { cn } from "../../../lib/utils";

/** The label and field spacing shared by view and card editors. */
export const EditorLabel = ({
  className,
  children,
  ...props
}: ComponentProps<"label">) => (
  <label className={cn("my-2 grid gap-[5px]", className)} {...props}>
    {children}
  </label>
);

export const EditorField = ({
  label,
  children,
}: {
  label: ReactNode;
  children: ReactNode;
}) => (
  <Field className="my-2 grid gap-[5px]">
    <FieldLabel>{label}</FieldLabel>
    {children}
  </Field>
);
