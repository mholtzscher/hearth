import {
  NumberInput as SdkNumberInput,
  NumberInputControl,
  NumberInputGroup,
} from "@ui-sdk/react/number-input";
import type { NumberInputOptions } from "@ui-sdk/react/number-input";
import type { AriaAttributes, Ref } from "react";

import { cn } from "../lib/utils.ts";
import { fieldSizeStyles, fieldStyles } from "./field.ts";
import type { ControlSize } from "./field.ts";

type NumberInputProps = NumberInputOptions &
  Pick<
    AriaAttributes,
    | "aria-label"
    | "aria-labelledby"
    | "aria-describedby"
    | "aria-invalid"
    | "aria-errormessage"
  > & {
    className?: string;
    id?: string;
    placeholder?: string;
    ref?: Ref<HTMLInputElement>;
    size?: ControlSize;
  };

const NumberInput = ({
  className,
  id,
  placeholder,
  ref,
  size = "default",
  "aria-label": label,
  "aria-labelledby": labelledBy,
  "aria-describedby": describedBy,
  "aria-invalid": invalid,
  "aria-errormessage": errorMessage,
  ...options
}: NumberInputProps) => (
  <SdkNumberInput className="min-w-0" {...options}>
    <NumberInputGroup>
      <NumberInputControl
        aria-label={label}
        aria-labelledby={labelledBy}
        aria-describedby={describedBy}
        aria-invalid={invalid}
        aria-errormessage={errorMessage}
        ref={ref}
        id={id}
        placeholder={placeholder}
        data-size={size}
        className={cn(fieldStyles, fieldSizeStyles[size], className)}
      />
    </NumberInputGroup>
  </SdkNumberInput>
);

export { NumberInput, type NumberInputProps };
