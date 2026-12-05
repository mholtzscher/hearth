import { act, renderHook } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import {
  ARRIVAL_DOT_MS,
  observationAge,
  useArrival,
  useArrivals,
} from "./observation";
import type { Arrival } from "./observation";

const observed = "2026-11-05T22:00:00Z";
const at = (minutes: number) => Date.parse(observed) + minutes * 60_000;
const later = (minutes: number) => new Date(at(minutes)).toISOString();
const reading = (minutes: number, shown: string): Arrival => ({
  updatedAt: later(minutes),
  shown,
});
const seconds = (count: number, shown: string) => reading(count / 60, shown);
const elapse = (ms: number) =>
  act(() => {
    vi.advanceTimersByTime(ms);
  });
const pair = (first: Arrival, second: Arrival) => [
  { ...first, key: "first" },
  { ...second, key: "second" },
];

describe("Observation", () => {
  afterEach(() => vi.useRealTimers());

  describe(observationAge, () => {
    it("keeps card ages compact at minute and hour boundaries", () => {
      expect(observationAge(observed, at(0.5))).toBe("just now");
      expect(observationAge(observed, at(3))).toBe("3m ago");
      expect(observationAge(observed, at(59))).toBe("59m ago");
      expect(observationAge(observed, at(60))).toBe("1h ago");
      expect(observationAge(observed, at(150))).toBe("2h ago");
    });

    it("keeps card ages compact at day boundaries", () => {
      expect(observationAge(observed, at(24 * 60))).toBe("1d ago");
      expect(observationAge(observed, at(45 * 24 * 60))).toBe("45d ago");
    });

    it("does not manufacture an age for invalid evidence", () => {
      expect(observationAge("invalid", at(1))).toBeUndefined();
    });

    it("uses full words for accessible labels at minute and hour boundaries", () => {
      expect(observationAge(observed, at(1), "long")).toBe("1 minute ago");
      expect(observationAge(observed, at(2), "long")).toBe("2 minutes ago");
      expect(observationAge(observed, at(60), "long")).toBe("1 hour ago");
      expect(observationAge(observed, at(150), "long")).toBe("2 hours ago");
    });

    it("uses full words for accessible labels at day boundaries", () => {
      expect(observationAge(observed, at(1440), "long")).toBe("1 day ago");
      expect(observationAge(observed, at(2880), "long")).toBe("2 days ago");
    });
  });

  describe(useArrival, () => {
    interface Props {
      value: Arrival | undefined;
    }
    const mount = (initialValue: Arrival | undefined) =>
      renderHook(({ value }: Props) => useArrival(value), {
        initialProps: { value: initialValue },
      });

    it("stays dark for the first reading a card shows", () => {
      expect(mount(reading(0, "21.5 °C")).result.current).toBeFalsy();
    });

    it("lights the dot for a change after a quiet spell, then clears", () => {
      vi.useFakeTimers();
      const { result, rerender } = mount(reading(0, "21.5 °C"));
      rerender({ value: reading(2, "21.6 °C") });
      expect(result.current).toBeTruthy();
      elapse(ARRIVAL_DOT_MS - 1);
      expect(result.current).toBeTruthy();
      elapse(1);
      expect(result.current).toBeFalsy();
    });

    it("stays dark when a sensor re-reports the same value", () => {
      const { result, rerender } = mount(reading(0, "21.5 °C"));
      rerender({ value: reading(3, "21.5 °C") });
      rerender({ value: reading(6, "21.5 °C") });
      expect(result.current).toBeFalsy();
    });

    it("never lights for a reading that changes every 10 seconds", () => {
      const { result, rerender } = mount(seconds(0, "100 W"));
      for (let step = 1; step <= 30; step += 1) {
        rerender({ value: seconds(step * 10, `${100 + step} W`) });
        expect(result.current).toBeFalsy();
      }
    });

    it("lights again once a chatty reading holds still for two minutes", () => {
      const { result, rerender } = mount(seconds(0, "100 W"));
      rerender({ value: seconds(10, "110 W") });
      rerender({ value: seconds(20, "120 W") });
      // Same-value reports keep the value still without counting as changes.
      rerender({ value: seconds(80, "120 W") });
      expect(result.current).toBeFalsy();
      rerender({ value: seconds(140, "130 W") });
      expect(result.current).toBeTruthy();
    });

    it("does not restart a lit dot", () => {
      vi.useFakeTimers();
      const { result, rerender } = mount(reading(0, "21.5 °C"));
      rerender({ value: reading(2, "21.6 °C") });
      elapse(ARRIVAL_DOT_MS / 2);
      rerender({ value: reading(4, "21.7 °C") });
      expect(result.current).toBeTruthy();
      elapse(ARRIVAL_DOT_MS / 2);
      expect(result.current).toBeFalsy();
    });

    it("drops news on a second reading while the dot is lit", () => {
      vi.useFakeTimers();
      const { result, rerender } = renderHook(
        ({ values }) => useArrivals(values),
        {
          initialProps: {
            values: pair(reading(0, "1"), reading(0, "2")),
          },
        }
      );
      rerender({ values: pair(reading(2, "3"), reading(0, "2")) });
      expect(result.current).toBeTruthy();
      elapse(ARRIVAL_DOT_MS / 2);
      rerender({ values: pair(reading(2, "3"), reading(3, "4")) });
      expect(result.current).toBeTruthy();
      elapse(ARRIVAL_DOT_MS / 2);
      expect(result.current).toBeFalsy();
      // The dropped change still counts as that reading's last change.
      rerender({ values: pair(reading(2, "3"), reading(4, "5")) });
      expect(result.current).toBeFalsy();
    });

    it("ignores an older observation, an ineligible gap, and a unit change without a new observation", () => {
      const { result, rerender } = mount(reading(5, "21.5 °C"));
      rerender({ value: reading(1, "20.0 °C") });
      rerender({ value: undefined });
      rerender({ value: reading(5, "70.7 °F") });
      // The next report matches what the card already shows in the new unit.
      rerender({ value: reading(8, "70.7 °F") });
      expect(result.current).toBeFalsy();
    });

    it("keeps the quiet window across a unit switch", () => {
      const { result, rerender } = mount(reading(0, "21.5 °C"));
      rerender({ value: reading(3, "21.5 °C") });
      rerender({ value: reading(3, "70.7 °F") });
      rerender({ value: reading(3.5, "70.9 °F") });
      expect(result.current).toBeTruthy();
    });

    it("restarts the quiet window for a change while ineligible", () => {
      const { result, rerender } = mount(reading(0, "21.5 °C"));
      rerender({ value: { ...reading(5, "22.0 °C"), eligible: false } });
      expect(result.current).toBeFalsy();
      rerender({ value: reading(6, "22.1 °C") });
      expect(result.current).toBeFalsy();
    });

    it("clears a lit dot on ineligibility without replaying it on recovery", () => {
      vi.useFakeTimers();
      const { result, rerender } = mount(reading(0, "21.5 °C"));
      rerender({ value: reading(2, "21.6 °C") });
      expect(result.current).toBeTruthy();
      elapse(ARRIVAL_DOT_MS / 2);
      rerender({ value: undefined });
      expect(result.current).toBeFalsy();
      rerender({ value: reading(2, "21.6 °C") });
      expect(result.current).toBeFalsy();
    });

    it("keeps a later dot after an earlier dot was cancelled", () => {
      vi.useFakeTimers();
      const { result, rerender } = mount(reading(0, "21.5 °C"));
      rerender({ value: reading(2, "21.6 °C") });
      expect(result.current).toBeTruthy();
      elapse(ARRIVAL_DOT_MS / 2);
      rerender({ value: undefined });
      rerender({ value: reading(2, "21.6 °C") });
      rerender({ value: reading(4, "21.7 °C") });
      expect(result.current).toBeTruthy();
      // The cancelled first dot must not end the later one early.
      elapse(ARRIVAL_DOT_MS - 1);
      expect(result.current).toBeTruthy();
      elapse(1);
      expect(result.current).toBeFalsy();
    });
  });
});
