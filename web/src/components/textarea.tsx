import { Textarea as SdkTextarea } from "@ui-sdk/react/textarea";
import type { ComponentProps } from "react";

import { cn } from "../lib/utils.ts";
import { fieldStyles } from "./field.ts";

type TextareaProps = Omit<ComponentProps<typeof SdkTextarea>, "className"> & {
  className?: string;
};

const Textarea = ({ className, ...props }: TextareaProps) => (
  <SdkTextarea
    className={cn(fieldStyles, "min-h-11 py-2", className)}
    {...props}
  />
);

export { Textarea, type TextareaProps };
