import { act, cleanup, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { MetricData, Resolved, SeriesData } from "../bindings/types";
import { Metric } from "./metric/metric";
import { ARRIVAL_DOT_MS } from "./observation";
import { TimeSeries } from "./time-series/time-series";

const metadata = (availability: string) => ({
  id: "ent_1",
  label: "Lamp",
  enabled: true,
  availability,
});
const reading = (
  observed_at: string,
  availability = "available",
  value = 21.5
): Resolved<MetricData> => ({
  status: "ready",
  metadata: metadata(availability),
  data: {
    value,
    observed_at,
    format: { unit_label: "°C", fraction_digits: 1 },
  },
});
const arrivalDot = () => document.querySelector('[data-slot="card-arrival"]');
const historyWithLatestValue = (
  to: string,
  mean = 21.5
): Resolved<SeriesData> => ({
  status: "ready",
  metadata: metadata("available"),
  data: {
    from: "2026-11-05T16:00:00Z",
    to,
    format: { unit_label: "°C", fraction_digits: 1 },
    buckets: [
      {
        start: "2026-11-05T21:58:45Z",
        end: "2026-11-05T22:00:00Z",
        min: 21,
        max: 22,
        mean,
      },
    ],
  },
});
const historyAtSynchronizedInterval = (
  to: string,
  mean: number
): Resolved<SeriesData> => ({
  status: "ready",
  metadata: metadata("available"),
  data: {
    from: "2026-11-05T16:00:00Z",
    to,
    format: { unit_label: "°C", fraction_digits: 1 },
    buckets: [
      {
        start: "2026-11-05T21:58:45Z",
        end: "2026-11-05T21:59:00Z",
        min: mean,
        max: mean,
        mean,
      },
    ],
  },
});
const historyWithAvailability = (
  to: string,
  mean: number,
  availability: string
): Resolved<SeriesData> => ({
  status: "ready",
  metadata: metadata(availability),
  data: {
    from: "2026-11-05T16:00:00Z",
    to,
    format: { unit_label: "°C", fraction_digits: 1 },
    buckets: [
      { start: "2026-11-05T21:58:45Z", end: to, min: mean, max: mean, mean },
    ],
  },
});

const secondsLater = (second: number) =>
  new Date(Date.parse("2026-11-05T22:00:00Z") + second * 1000).toISOString();
const refreshedChart = (minute: number) => (
  <TimeSeries
    title="Power"
    series={[
      {
        resource: historyWithAvailability(
          `2026-11-05T22:0${minute}:00Z`,
          20 + minute,
          "available"
        ),
      },
    ]}
  />
);

describe("card arrivals", () => {
  afterEach(() => {
    cleanup();
    vi.useRealTimers();
  });

  it("lights the card dot when a newer observation changes a still value, then clears", () => {
    vi.useFakeTimers();
    const { rerender } = render(
      <Metric label="Living room" resource={reading("2026-11-05T22:00:00Z")} />,
      { wrapper: MemoryRouter }
    );
    // Opening a view shows the current reading without lighting it.
    expect(arrivalDot()).toBeNull();
    // A re-report of the same value stays dark.
    rerender(
      <Metric label="Living room" resource={reading("2026-11-05T22:00:30Z")} />
    );
    expect(arrivalDot()).toBeNull();
    // A raw change below the card's precision still displays 21.5 and stays dark.
    rerender(
      <Metric
        label="Living room"
        resource={reading("2026-11-05T22:00:45Z", "available", 21.54)}
      />
    );
    expect(arrivalDot()).toBeNull();
    rerender(
      <Metric
        label="Living room"
        resource={reading("2026-11-05T22:02:00Z", "available", 21.6)}
      />
    );
    // The dot sits just before the age it marks.
    expect(arrivalDot()?.nextElementSibling).toBe(
      document.querySelector('[data-slot="card-footer"] time')
    );
    act(() => {
      vi.advanceTimersByTime(ARRIVAL_DOT_MS / 2);
    });
    // Re-reporting the changed value does not extend the lit dot.
    rerender(
      <Metric
        label="Living room"
        resource={reading("2026-11-05T22:02:01Z", "available", 21.6)}
      />
    );
    act(() => {
      vi.advanceTimersByTime(ARRIVAL_DOT_MS / 2);
    });
    expect(arrivalDot()).toBeNull();
  });

  it("never lights for an unavailable Entity", () => {
    const { rerender } = render(
      <Metric
        label="Garage"
        resource={reading("2026-11-05T22:00:00Z", "unavailable")}
      />,
      { wrapper: MemoryRouter }
    );
    rerender(
      <Metric
        label="Garage"
        resource={reading("2026-11-05T22:03:00Z", "unavailable", 22)}
      />
    );
    expect(arrivalDot()).toBeNull();
  });

  it("lights a chart when refreshed history changes a series' latest value after it held still", () => {
    const { rerender } = render(
      <TimeSeries
        title="Temperature"
        series={[{ resource: historyWithLatestValue("2026-11-05T21:59:00Z") }]}
      />,
      { wrapper: MemoryRouter }
    );
    expect(arrivalDot()).toBeNull();
    rerender(
      <TimeSeries
        title="Temperature"
        series={[{ resource: historyWithLatestValue("2026-11-05T21:59:30Z") }]}
      />
    );
    expect(arrivalDot()).toBeNull();
    rerender(
      <TimeSeries
        title="Temperature"
        series={[
          { resource: historyWithLatestValue("2026-11-05T21:59:45Z", 21.54) },
        ]}
      />
    );
    expect(arrivalDot()).toBeNull();
    rerender(
      <TimeSeries
        title="Temperature"
        series={[
          { resource: historyWithLatestValue("2026-11-05T22:01:00Z", 21.8) },
        ]}
      />
    );
    expect(
      screen
        .getByRole("article", { name: "Temperature" })
        .querySelector('[data-slot="card-arrival"]')
    ).not.toBeNull();
  });

  it("waits for a coherent chart refresh before lighting for a changed sibling series", () => {
    const next = "2026-11-05T22:01:00Z";
    const old = "2026-11-05T21:59:00Z";
    const { rerender } = render(
      <TimeSeries
        title="Rooms"
        series={[
          { label: "One", resource: historyAtSynchronizedInterval(old, 21.5) },
          { label: "Two", resource: historyAtSynchronizedInterval(old, 22) },
        ]}
      />,
      { wrapper: MemoryRouter }
    );
    rerender(
      <TimeSeries
        title="Rooms"
        series={[
          { label: "One", resource: historyAtSynchronizedInterval(next, 21.5) },
          { label: "Two", resource: historyAtSynchronizedInterval(old, 22) },
        ]}
      />
    );
    expect(arrivalDot()).toBeNull();
    expect(
      screen.getByText(
        "Showing the last synchronized interval while readings refresh."
      )
    ).toBeTruthy();
    rerender(
      <TimeSeries
        title="Rooms"
        series={[
          { label: "One", resource: historyAtSynchronizedInterval(next, 21.5) },
          { label: "Two", resource: historyAtSynchronizedInterval(next, 22.4) },
        ]}
      />
    );
    expect(arrivalDot()).not.toBeNull();
  });

  it.each(["unavailable", "disabled"] as const)(
    "ends a lit Metric dot immediately when its Entity becomes %s",
    (state) => {
      vi.useFakeTimers();
      const first = reading("2026-11-05T22:00:00Z");
      const changed = reading("2026-11-05T22:02:00Z", "available", 21.6);
      const { rerender } = render(<Metric resource={first} />, {
        wrapper: MemoryRouter,
      });
      rerender(<Metric resource={changed} />);
      expect(arrivalDot()).not.toBeNull();
      if (!changed.metadata) {
        throw new Error("Expected reading metadata");
      }
      const ineligible = {
        ...changed,
        metadata: {
          ...changed.metadata,
          enabled: state !== "disabled",
          availability: state === "unavailable" ? "unavailable" : "available",
        },
      };
      rerender(<Metric resource={ineligible} />);
      expect(arrivalDot()).toBeNull();
      expect(
        screen.getByText(state === "disabled" ? "Disabled" : "Unavailable")
      ).toBeTruthy();
      rerender(<Metric resource={changed} />);
      expect(arrivalDot()).toBeNull();
      rerender(
        <Metric resource={reading("2026-11-05T22:04:00Z", "available", 21.7)} />
      );
      expect(arrivalDot()).not.toBeNull();
    }
  );

  it("does not replay a history change already displayed while unavailable", () => {
    const { rerender } = render(
      <TimeSeries
        title="Temperature"
        series={[
          {
            resource: historyWithAvailability(
              "2026-11-05T22:00:00Z",
              21,
              "available"
            ),
          },
        ]}
      />,
      { wrapper: MemoryRouter }
    );
    rerender(
      <TimeSeries
        title="Temperature"
        series={[
          {
            resource: historyWithAvailability(
              "2026-11-05T22:03:00Z",
              22,
              "unavailable"
            ),
          },
        ]}
      />
    );
    expect(arrivalDot()).toBeNull();
    rerender(
      <TimeSeries
        title="Temperature"
        series={[
          {
            resource: historyWithAvailability(
              "2026-11-05T22:03:00Z",
              22,
              "available"
            ),
          },
        ]}
      />
    );
    expect(arrivalDot()).toBeNull();
  });

  it("stays dark for a Metric that changes every 10 seconds", () => {
    const { rerender } = render(
      <Metric resource={reading(secondsLater(0))} />,
      {
        wrapper: MemoryRouter,
      }
    );
    for (let step = 1; step <= 18; step += 1) {
      rerender(
        <Metric
          resource={reading(secondsLater(step * 10), "available", 21.5 + step)}
        />
      );
      expect(arrivalDot()).toBeNull();
    }
  });

  it("stays dark for a chart whose latest value changes at every 60-second refresh", () => {
    const { rerender } = render(refreshedChart(0), { wrapper: MemoryRouter });
    for (let minute = 1; minute <= 5; minute += 1) {
      rerender(refreshedChart(minute));
      expect(arrivalDot()).toBeNull();
    }
  });
});
