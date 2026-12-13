import { Input as SdkInput } from "@ui-sdk/react/input";
import type { ComponentProps } from "react";

import { cn } from "../lib/utils.ts";
import { fieldSizeStyles, fieldStyles } from "./field.ts";
import type { ControlSize } from "./field.ts";

type InputProps = Omit<
  ComponentProps<typeof SdkInput>,
  "className" | "size" | "value" | "defaultValue"
> & {
  className?: string;
  value?: string | number;
  defaultValue?: string | number;
  size?: ControlSize;
};

const Input = ({
  className,
  value,
  defaultValue,
  size = "default",
  ...props
}: InputProps) => (
  <SdkInput
    value={value?.toString()}
    defaultValue={defaultValue?.toString()}
    data-size={size}
    className={cn(
      fieldStyles,
      fieldSizeStyles[size],
      "file:text-label file:text-foreground file:inline-flex file:h-6 file:border-0 file:bg-transparent file:font-medium",
      className
    )}
    {...props}
  />
);

export { Input, type InputProps };
export { InputClear, InputGroup } from "@ui-sdk/react/input";
