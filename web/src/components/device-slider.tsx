import {
  Slider,
  SliderControl,
  SliderIndicator,
  SliderThumb,
  SliderTrack,
} from "@ui-sdk/react/slider";
import { useEffect, useEffectEvent, useRef, useState } from "react";

import { cn } from "../lib/utils";

export const KEYBOARD_SETTLE_MS = 500;

interface SliderPreview {
  kind: "pointer" | "keyboard";
  value: number;
}

interface DeviceSliderProps {
  label: string;
  min: number;
  max: number;
  step?: number;
  value: number | undefined;
  disabled: boolean;
  busy?: boolean;
  className?: string;
  quiet?: boolean;
  spectrum?: string;
  commitUnchanged?: boolean;
  variant?: "compact" | "level";
  valueText: (value: number) => string;
  onPreview?: (value: number | undefined) => void;
  onCommit: (value: number) => void;
}

const CompactTrack = ({
  label,
  quiet,
  spectrum,
  disabled,
}: Pick<DeviceSliderProps, "label" | "quiet" | "spectrum" | "disabled">) => (
  <SliderTrack
    className="bg-gray-4 data-disabled:bg-gray-3 relative h-1 w-full rounded-xs"
    style={spectrum && !disabled ? { background: spectrum } : undefined}
  >
    {!spectrum && (
      <SliderIndicator
        data-quiet={(quiet && !disabled) || undefined}
        className="bg-violet data-quiet:bg-gray-6 data-disabled:bg-gray-5 h-full rounded-xs"
      />
    )}
    <SliderThumb
      aria-label={label}
      data-quiet={(quiet && !disabled) || undefined}
      className={cn(
        "has-focus-visible:outline-ring size-[18px] rounded-full has-focus-visible:outline-2 has-focus-visible:outline-offset-3",
        spectrum
          ? "border-gray-10 bg-gray-2 data-disabled:border-gray-6 border-2"
          : "bg-gray-10 data-quiet:bg-gray-8 data-disabled:bg-gray-6"
      )}
    />
  </SliderTrack>
);

export const DeviceSlider = ({
  label,
  min,
  max,
  step = 1,
  value,
  disabled,
  busy,
  className,
  quiet,
  spectrum,
  commitUnchanged = true,
  variant = "compact",
  valueText,
  onPreview,
  onCommit,
}: DeviceSliderProps) => {
  const level = variant === "level";
  const [preview, setPreview] = useState<SliderPreview>();
  const shown = preview?.value ?? value;
  const position = Math.min(max, Math.max(min, shown ?? min));
  const text = shown === undefined ? undefined : valueText(shown);
  const pointer = useRef<{ id: number; value?: number }>(undefined);
  const cancel = () => {
    pointer.current = undefined;
    setPreview(undefined);
    onPreview?.(undefined);
  };
  const commit = (next: number | undefined) => {
    cancel();
    if (
      !disabled &&
      next !== undefined &&
      (commitUnchanged || next !== value)
    ) {
      onCommit(next);
    }
  };
  const settle = useEffectEvent(commit);
  const discard = useEffectEvent(cancel);
  useEffect(() => {
    if (disabled && (preview || pointer.current)) {
      discard();
    } else if (preview?.kind === "keyboard") {
      const timer = setTimeout(() => settle(preview.value), KEYBOARD_SETTLE_MS);
      return () => clearTimeout(timer);
    }
  }, [disabled, preview]);

  return (
    <Slider
      className={cn(
        level
          ? "bg-gray-2 text-foreground text-label has-focus-visible:outline-ring h-16 w-full rounded-md has-focus-visible:outline-2 has-focus-visible:outline-offset-3 data-disabled:opacity-50"
          : "h-11 w-full",
        className
      )}
      min={min}
      max={max}
      step={step}
      largeStep={Math.min(step * 10, max - min)}
      thumbAlignment={level ? "center" : "edge"}
      value={position}
      format={() => text ?? "No value"}
      aria-label={label}
      aria-busy={busy || undefined}
      aria-disabled={disabled || undefined}
      disabled={disabled}
      onKeyDown={(event) => {
        if (event.key === "Escape" && pointer.current) {
          cancel();
        }
      }}
      onPointerDownCapture={(event) => {
        if (pointer.current) {
          event.stopPropagation();
        } else if (!disabled && event.isPrimary && event.button === 0) {
          // A stationary press can accept a keyboard draft. With no draft,
          // media keeps following its playhead until the user actually moves.
          const draft = commitUnchanged ? position : preview?.value;
          pointer.current = { id: event.pointerId, value: draft };
          if (draft !== undefined) {
            setPreview({ kind: "pointer", value: draft });
          }
        }
      }}
      onPointerCancel={(event) => {
        if (pointer.current?.id === event.pointerId) {
          cancel();
        }
      }}
      onPointerUp={(event) => {
        const press = pointer.current;
        if (press?.id === event.pointerId) {
          // A microtask can run before the SDK flushes the last move at
          // document. Wait for window bubbling to confirm unchanged presses.
          window.addEventListener(
            "pointerup",
            (up) => {
              if (up === event.nativeEvent && pointer.current === press) {
                commit(press.value);
              }
            },
            { once: true }
          );
        }
      }}
      onValueChange={(next, details) => {
        if (details.reason === "drag" || details.reason === "track-press") {
          if (pointer.current) {
            pointer.current.value = next;
            onPreview?.(next);
            setPreview({ kind: "pointer", value: next });
          }
        } else if (pointer.current) {
          details.cancel();
        } else {
          onPreview?.(next);
          setPreview({ kind: "keyboard", value: next });
        }
      }}
      onValueCommit={(_, { event }) => {
        if (event?.type === "pointercancel") {
          cancel();
        } else if (event?.type === "pointerup" && pointer.current) {
          // The SDK commit argument can lag the last onValueChange by a frame.
          commit(pointer.current.value);
        }
      }}
      onBlur={() => {
        if (preview?.kind === "keyboard") {
          commit(position);
        }
      }}
    >
      <SliderControl className="flex h-full cursor-pointer touch-none items-center select-none data-disabled:cursor-not-allowed">
        {level ? (
          <SliderTrack className="relative grid size-full place-items-center overflow-hidden rounded-md">
            <SliderIndicator className="bg-violet/63 h-full" />
            <SliderThumb
              aria-label={label}
              className="pointer-events-none size-px"
            />
            <span
              aria-hidden="true"
              data-slot="level"
              className="pointer-events-none relative"
            >
              {text ?? "—"}
            </span>
          </SliderTrack>
        ) : (
          <CompactTrack
            label={label}
            quiet={quiet}
            spectrum={spectrum}
            disabled={disabled}
          />
        )}
      </SliderControl>
    </Slider>
  );
};
