import {
  Checkbox as SdkCheckbox,
  CheckboxIndicator,
} from "@ui-sdk/react/checkbox";
import { CheckIcon } from "lucide-react";
import type { ComponentProps } from "react";

import { cn } from "../lib/utils.ts";
import { fieldSizeStyles } from "./field.ts";
import type { ControlSize } from "./field.ts";

type CheckboxProps = Omit<
  ComponentProps<typeof SdkCheckbox>,
  | "checked"
  | "children"
  | "className"
  | "defaultChecked"
  | "onCheckedChange"
  | "parent"
> & {
  checked?: boolean;
  defaultChecked?: boolean;
  onCheckedChange?: (checked: boolean) => void;
  className?: string;
  size?: ControlSize;
};

const Checkbox = ({
  className,
  onCheckedChange,
  size = "default",
  ...props
}: CheckboxProps) => (
  <SdkCheckbox
    {...props}
    data-size={size}
    className={cn(
      "group/checkbox inline-flex shrink-0 cursor-pointer items-center justify-center rounded-md data-disabled:cursor-not-allowed data-disabled:opacity-50",
      fieldSizeStyles[size],
      className
    )}
    onCheckedChange={(checked) => onCheckedChange?.(checked === true)}
  >
    <span
      data-slot="checkbox-box"
      className="border-gray-7 bg-card text-gray-1 group-data-checked/checkbox:border-violet group-data-checked/checkbox:bg-violet group-aria-invalid/checkbox:border-destructive! inline-flex size-4 items-center justify-center rounded-xs border"
    >
      <CheckboxIndicator>
        <CheckIcon aria-hidden="true" className="size-3.5" strokeWidth={3} />
      </CheckboxIndicator>
    </span>
  </SdkCheckbox>
);

export { Checkbox, type CheckboxProps };
