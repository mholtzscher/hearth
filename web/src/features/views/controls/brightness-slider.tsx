import {
  Slider,
  SliderControl,
  SliderIndicator,
  SliderThumb,
  SliderTrack,
} from "@ui-sdk/react/slider";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { ReactNode } from "react";

import { cn } from "../../../lib/utils";
import type { FieldEntity } from "../bindings/entity";
import { useControl } from "../data/provider";
import { useRefusal } from "./command-motion";
import { ControlStatus } from "./control-status";

/** Keyboard steps send once they settle for this long. */
export const KEYBOARD_SETTLE_MS = 500;
const MAX = 100;
const MIN = 1;
const clamp = (value: number) => Math.min(MAX, Math.max(MIN, value));

/**
 * A light's brightness from 1 to 100 %. Only the power switch turns a light
 * off. The value follows the pointer locally and sends once on release.
 * Keyboard steps send after they settle. While a Command is pending the slider
 * shows the requested level; otherwise it shows observed State, so an observed
 * 0 % reads 0 % with the thumb at the minimum.
 */
export const BrightnessSlider = ({
  entity,
  label,
  feedback,
}: {
  entity: FieldEntity;
  label: string;
  feedback?: ReactNode;
}) => {
  const [state, request] = useControl({
    entityId: entity.id,
    operation: "set",
  });
  const [draft, setDraft] = useState<number>();
  const drag = useRef<{ pointerId: number; value: number }>(undefined);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);

  const working = state.phase === "pending" || state.phase === "confirming";
  const refusal = useRefusal(state);
  const observed =
    typeof entity.state?.value === "number" ? entity.state.value : undefined;
  const target =
    working && typeof state.requested === "number" ? state.requested : observed;
  const shown = draft ?? target;
  // A settle timer fires after later commits; it compares against the current target.
  const latest = useRef({ request, target });
  useLayoutEffect(() => {
    latest.current = { request, target };
  }, [request, target]);

  const cancelSettle = () => {
    clearTimeout(timer.current);
    timer.current = undefined;
  };
  const commit = (value: number | undefined) => {
    cancelSettle();
    setDraft(undefined);
    if (value !== undefined && value !== latest.current.target) {
      latest.current.request(value);
    }
  };

  const cancelDrag = () => {
    drag.current = undefined;
    commit(undefined);
  };
  const settle = (value: number) => {
    cancelSettle();
    setDraft(value);
    timer.current = setTimeout(() => commit(value), KEYBOARD_SETTLE_MS);
  };
  const position = clamp(shown ?? MIN);
  const valueText = shown === undefined ? "No value" : `${shown} %`;
  return (
    <div data-slot="brightness-control" className="mt-3">
      <div className="text-muted-foreground text-label mb-2">Brightness</div>
      <Slider
        className={cn(
          "bg-gray-2 text-foreground text-label has-focus-visible:outline-ring h-16 w-full rounded-md has-focus-visible:outline-2 has-focus-visible:outline-offset-3 data-disabled:opacity-50",
          refusal
        )}
        min={MIN}
        max={MAX}
        step={1}
        largeStep={5}
        value={position}
        format={() => valueText}
        aria-label={label}
        aria-busy={working || undefined}
        aria-disabled={!entity.enabled || undefined}
        disabled={!entity.enabled}
        onKeyDownCapture={(event) => {
          if (!entity.enabled) {
            return;
          }
          if (event.key === "Escape" && drag.current) {
            cancelDrag();
          }
          // The SDK shares largeStep between Shift+Arrow and Page keys.
          if (event.key === "PageUp" || event.key === "PageDown") {
            event.preventDefault();
            event.stopPropagation();
            if (!drag.current) {
              settle(clamp(position + (event.key === "PageUp" ? 10 : -10)));
            }
          }
        }}
        onPointerDownCapture={(event) => {
          if (!entity.enabled || !event.isPrimary || event.button !== 0) {
            return;
          }
          cancelSettle();
          drag.current = { pointerId: event.pointerId, value: position };
          setDraft(position);
          event.currentTarget.setPointerCapture?.(event.pointerId);
        }}
        onPointerCancelCapture={(event) => {
          if (drag.current?.pointerId === event.pointerId) {
            cancelDrag();
          }
        }}
        onPointerUp={(event) => {
          // The SDK skips onValueCommit for presses at the current position.
          if (drag.current && drag.current.pointerId === event.pointerId) {
            const { value } = drag.current;
            drag.current = undefined;
            commit(entity.enabled ? value : undefined);
          }
        }}
        onValueChange={(value, details) => {
          if (details.reason === "drag" || details.reason === "track-press") {
            if (drag.current) {
              drag.current.value = value;
              setDraft(value);
            }
          } else if (drag.current) {
            details.cancel();
          } else {
            settle(value);
          }
        }}
        onBlur={() => {
          if (timer.current !== undefined) {
            commit(draft);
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
              {shown === undefined ? "—" : valueText}
            </span>
          </SliderTrack>
        </SliderControl>
      </Slider>
      {feedback ?? (
        <ControlStatus
          entityId={entity.id}
          pending={(requested) =>
            `Setting brightness to ${String(requested)} %…`
          }
        />
      )}
    </div>
  );
};
