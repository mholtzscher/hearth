import {
  SegmentedControlIndicator,
  SegmentedControlItem,
  SegmentedControl as SegmentedControlRoot,
} from "@ui-sdk/react/segmented-control";
import { useRef } from "react";
import type { KeyboardEvent, ReactNode } from "react";

export interface SegmentedControlProps<T extends string> {
  /** The accessible name of the group. */
  label: string;
  value: T;
  onValueChange: (value: T) => void;
  options: { value: T; label: ReactNode; disabled?: boolean }[];
  /** The minimum height of each segment: 32px by default or 44px for touch. */
  size?: "default" | "touch";
  disabled?: boolean;
}

const segmentClasses =
  "min-w-0 rounded-xs px-2 text-label text-gray-9 [overflow-wrap:anywhere] transition-colors duration-feedback " +
  "hover:not-disabled:data-unchecked:bg-gray-3 hover:not-disabled:data-unchecked:text-foreground " +
  "data-checked:text-violet-text data-checked:duration-state";

const selectionClasses =
  "pointer-events-none absolute top-0 left-0 -z-10 rounded-xs bg-violet-soft shadow-[inset_0_0_0_1px_var(--violet)] " +
  "w-(--segmented-control-indicator-width) h-(--segmented-control-indicator-height) " +
  "translate-x-(--segmented-control-indicator-left) translate-y-(--segmented-control-indicator-top) " +
  "transition-[translate,opacity] duration-layout data-disabled:opacity-50 " +
  "data-[activation-direction=none]:transition-opacity data-[activation-direction=none]:duration-state " +
  "motion-reduce:transition-opacity motion-reduce:duration-state " +
  "not-data-visible:opacity-0 not-data-visible:fade-segment-out!";

export const SegmentedControl = <T extends string>({
  label,
  value,
  onValueChange,
  options,
  size = "default",
  disabled,
}: SegmentedControlProps<T>) => {
  const selected = options.find((option) => option.value === value);
  const items = useRef(new Map<T, HTMLButtonElement>());

  // Radio navigation has no Home/End, and Enter normally submits a form.
  const handleKeyDown = (event: KeyboardEvent<HTMLButtonElement>, item: T) => {
    if (event.altKey || event.metaKey || event.ctrlKey || event.shiftKey) {
      return;
    }
    if (event.key === "Enter" || (event.key === " " && item === value)) {
      event.preventDefault();
      onValueChange(item);
      return;
    }
    if (event.key !== "Home" && event.key !== "End") {
      return;
    }
    event.preventDefault();
    const target =
      event.key === "Home"
        ? options.find((option) => !option.disabled)
        : options.findLast((option) => !option.disabled);
    if (target) {
      items.current.get(target.value)?.focus();
      if (target.value !== value) {
        onValueChange(target.value);
      }
    }
  };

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
      onKeyDownCapture={(event) => {
        // Vertical arrows scroll the page instead of issuing a device command.
        if (event.key === "ArrowUp" || event.key === "ArrowDown") {
          event.stopPropagation();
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
          ref={(element) => {
            if (element) {
              items.current.set(option.value, element);
            } else {
              items.current.delete(option.value);
            }
          }}
          data-reduced-motion="fade"
          value={option.value}
          disabled={disabled || option.disabled}
          onKeyDown={(event) => handleKeyDown(event, option.value)}
          onClick={() => {
            if (option === selected) {
              onValueChange(option.value);
            }
          }}
          className={`${segmentClasses} ${size === "touch" ? "min-h-11" : "min-h-8"}`}
        >
          {option.label}
        </SegmentedControlItem>
      ))}
    </SegmentedControlRoot>
  );
};
