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
const MAX = 100;

interface LevelPreview {
  kind: "pointer" | "keyboard";
  value: number;
}

export const LevelSlider = ({
  label,
  min,
  value,
  disabled,
  busy,
  className,
  onCommit,
}: {
  label: string;
  min: number;
  value: number | undefined;
  disabled: boolean;
  busy: boolean;
  className?: string;
  onCommit: (value: number) => void;
}) => {
  const [preview, setPreview] = useState<LevelPreview>();
  const shown = preview?.value ?? value;
  const clamp = (level: number) => Math.min(MAX, Math.max(min, level));
  const position = clamp(shown ?? min);
  const valueText = shown === undefined ? undefined : `${shown} %`;
  const pointer = useRef<{ id: number; value: number }>(undefined);
  const commit = (next: number) => {
    setPreview(undefined);
    if (!disabled) {
      onCommit(next);
    }
  };
  const cancel = () => {
    pointer.current = undefined;
    setPreview(undefined);
  };
  // The SDK flushes the last move during pointerup, after the local handler.
  const release = () => {
    queueMicrotask(() => {
      if (pointer.current) {
        const { value: finalValue } = pointer.current;
        pointer.current = undefined;
        commit(finalValue);
      }
    });
  };
  const settle = useEffectEvent(commit);
  useEffect(() => {
    if (preview?.kind === "keyboard") {
      const timer = setTimeout(() => settle(preview.value), KEYBOARD_SETTLE_MS);
      return () => clearTimeout(timer);
    }
  }, [preview]);

  return (
    <Slider
      className={cn(
        "bg-gray-2 text-foreground text-label has-focus-visible:outline-ring h-16 w-full rounded-md has-focus-visible:outline-2 has-focus-visible:outline-offset-3 data-disabled:opacity-50",
        className
      )}
      min={min}
      max={MAX}
      largeStep={5}
      value={position}
      format={() => valueText ?? "No value"}
      aria-label={label}
      aria-busy={busy || undefined}
      aria-disabled={disabled || undefined}
      disabled={disabled}
      onKeyDownCapture={(event) => {
        // The SDK shares largeStep between Shift+Arrow and Page keys.
        if (!disabled && (event.key === "PageUp" || event.key === "PageDown")) {
          event.preventDefault();
          event.stopPropagation();
          const next = clamp(position + (event.key === "PageUp" ? 10 : -10));
          if (!pointer.current && next !== shown) {
            setPreview({ kind: "keyboard", value: next });
          }
        }
      }}
      onKeyDown={(event) => {
        if (event.key === "Escape" && pointer.current) {
          cancel();
        }
      }}
      onPointerDownCapture={(event) => {
        if (pointer.current) {
          event.stopPropagation();
        } else if (!disabled && event.isPrimary && event.button === 0) {
          pointer.current = { id: event.pointerId, value: position };
          setPreview({ kind: "pointer", value: position });
        }
      }}
      onPointerCancel={(event) => {
        if (pointer.current?.id === event.pointerId) {
          cancel();
        }
      }}
      onPointerUp={(event) => {
        // The SDK skips commits for presses at the current position.
        if (pointer.current?.id === event.pointerId) {
          release();
        }
      }}
      onValueChange={(next, details) => {
        if (details.reason === "drag" || details.reason === "track-press") {
          if (pointer.current) {
            pointer.current.value = next;
            setPreview({ kind: "pointer", value: next });
          }
        } else if (pointer.current) {
          details.cancel();
        } else {
          setPreview({ kind: "keyboard", value: next });
        }
      }}
      onValueCommit={(_, { event }) => {
        if (event?.type === "pointercancel") {
          cancel();
        } else if (event?.type === "pointerup") {
          release();
        }
      }}
      onBlur={() => {
        if (preview?.kind === "keyboard") {
          commit(position);
        }
      }}
    >
      <SliderControl className="h-full cursor-pointer touch-none select-none data-disabled:cursor-not-allowed">
        <SliderTrack className="relative grid size-full place-items-center overflow-hidden rounded-md">
          <SliderIndicator className="bg-violet/40 h-full" />
          <SliderThumb
            aria-label={label}
            className="pointer-events-none size-px"
          />
          <span
            aria-hidden="true"
            data-slot="level"
            className="pointer-events-none relative"
          >
            {valueText ?? "—"}
          </span>
        </SliderTrack>
      </SliderControl>
    </Slider>
  );
};
