import {
  Select as SdkSelect,
  SelectContent,
  SelectItem,
  SelectItemIndicator,
  SelectTrigger,
  SelectValue,
} from "@ui-sdk/react/select";
import { Check, ChevronDown } from "lucide-react";
import type * as React from "react";

import { cn } from "../lib/utils.ts";
import { fieldSizeStyles, fieldStyles } from "./field.ts";
import type { ControlSize } from "./field.ts";

interface SelectOption {
  value: string;
  label: string;
  disabled?: boolean;
}

interface SelectProps extends React.AriaAttributes {
  id?: string;
  className?: string;
  size?: ControlSize;
  name?: string;
  required?: boolean;
  disabled?: boolean;
  ref?: React.Ref<HTMLButtonElement>;
  options: readonly SelectOption[];
  value: string | null;
  onValueChange: (value: string | null) => void;
}

const Select = ({
  className,
  size = "default",
  name,
  required,
  disabled,
  options,
  value,
  onValueChange,
  ...trigger
}: SelectProps) => (
  <SdkSelect<string>
    items={[...options]}
    value={value}
    onValueChange={(next) => onValueChange(next)}
    name={name}
    required={required}
    disabled={disabled}
  >
    <SelectTrigger
      {...trigger}
      data-size={size}
      className={cn(
        fieldStyles,
        fieldSizeStyles[size],
        "flex items-center justify-between gap-2 text-start",
        className
      )}
    >
      <SelectValue className="truncate" />
      <ChevronDown aria-hidden="true" className="size-4 shrink-0" />
    </SelectTrigger>
    <SelectContent className="rounded-card border-input bg-popover text-label text-popover-foreground max-h-(--available-height) max-w-(--available-width) min-w-(--anchor-width) overflow-y-auto overscroll-contain border p-1.5 text-start font-normal shadow-[0_18px_60px_#0008]">
      {options.map((option) => (
        <SelectItem
          key={option.value}
          value={option.value}
          label={option.label}
          disabled={option.disabled}
          className="data-highlighted:bg-accent data-selected:text-link flex min-h-8 cursor-pointer items-center justify-between gap-2 rounded-md px-2 py-1 wrap-anywhere data-disabled:cursor-not-allowed data-disabled:opacity-50 pointer-coarse:min-h-11"
        >
          {option.label}
          <SelectItemIndicator className="shrink-0">
            <Check aria-hidden="true" className="size-4" />
          </SelectItemIndicator>
        </SelectItem>
      ))}
    </SelectContent>
  </SdkSelect>
);

export { Select, type SelectOption, type SelectProps };
