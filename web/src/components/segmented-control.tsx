import {
  SegmentedControlIndicator,
  SegmentedControlItem,
  SegmentedControl as SegmentedControlRoot,
} from "@ui-sdk/react/segmented-control";
import type { ReactNode } from "react";

export interface SegmentedControlProps<T extends string> {
  label: string;
  value: T;
  onValueChange: (value: T) => void;
  options: { value: T; label: ReactNode; disabled?: boolean }[];
  size?: "default" | "touch";
  disabled?: boolean;
}

const segmentClasses =
  "min-w-0 focus-visible:z-10 rounded-xs px-2 text-label text-gray-9 [overflow-wrap:anywhere] transition-colors duration-feedback " +
  "hover:not-disabled:data-unchecked:bg-gray-3 hover:not-disabled:data-unchecked:text-foreground " +
  "data-checked:text-violet-text data-checked:duration-state";

const selectionClasses =
  "pointer-events-none absolute top-0 left-0 -z-10 rounded-xs bg-violet-soft shadow-[inset_0_0_0_1px_var(--violet)] " +
  "w-(--segmented-control-indicator-width) h-(--segmented-control-indicator-height) " +
  "translate-x-(--segmented-control-indicator-left) translate-y-(--segmented-control-indicator-top) " +
  "transition-[translate] duration-layout data-disabled:opacity-50 " +
  "data-visible:data-[activation-direction=none]:transition-opacity data-visible:data-[activation-direction=none]:duration-state " +
  "motion-reduce:data-visible:transition-opacity motion-reduce:data-visible:duration-state " +
  "not-data-visible:opacity-0 not-data-visible:transition-none";

export const SegmentedControl = <T extends string>({
  label,
  value,
  onValueChange,
  options,
  size = "default",
  disabled,
}: SegmentedControlProps<T>) => {
  const selected = options.find((option) => option.value === value);

  return (
    <SegmentedControlRoot
      aria-label={label}
      value={selected?.value ?? null}
      disabled={disabled}
      onValueChange={(next) => {
        if (next !== null) {
          onValueChange(next);
        }
      }}
      className="border-gray-4 bg-card relative isolate grid min-w-0 auto-cols-fr grid-flow-col gap-0.5 rounded-md border p-0.5"
    >
      <SegmentedControlIndicator
        data-reduced-motion="fade"
        data-disabled={disabled || selected?.disabled || undefined}
        className={selectionClasses}
      />
      {options.map((option) => (
        <SegmentedControlItem
          key={option.value}
          data-reduced-motion="fade"
          value={option.value}
          disabled={disabled || option.disabled}
          className={`${segmentClasses} ${size === "touch" ? "min-h-11" : "min-h-8"}`}
        >
          {option.label}
        </SegmentedControlItem>
      ))}
    </SegmentedControlRoot>
  );
};
