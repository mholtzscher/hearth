// @vitest-environment node
import { describe, expect, it } from "vitest";

import type { OutlookCell, OutlookReading } from "../../bindings/outlook";
import type { ScaleBand } from "../../bindings/quantity";
import { concerning, drawOutlook, peakOf, worstOf, worstText } from "./model";

const pollen: ScaleBand[] = [
  { from: 1, words: "Low", concern: "normal" },
  { from: 2, words: "Moderate", concern: "elevated" },
  { from: 3, words: "High", concern: "elevated" },
  { from: 4, words: "Very high", concern: "high" },
  { from: 5, words: "Extreme", concern: "high" },
];
const air: ScaleBand[] = [
  { from: 1, words: "Good", concern: "normal" },
  { from: 2, words: "Moderate", concern: "elevated" },
  { from: 3, words: "Unhealthy for sensitive groups", concern: "elevated" },
  { from: 4, words: "Unhealthy", concern: "high" },
  { from: 5, words: "Very unhealthy", concern: "high" },
  { from: 6, words: "Hazardous", concern: "high" },
];
const soil: ScaleBand[] = [
  { from: 0, words: "Dry", concern: "neutral" },
  { from: 20, words: "Moist", concern: "neutral" },
  { from: 60, words: "Wet", concern: "neutral" },
];

const cell = (
  value: number,
  bands: ScaleBand[],
  count?: number
): OutlookCell => ({
  value,
  quantity: {
    unit: "1",
    label: "",
    fraction_digits: 0,
    scale: { kind: "category", bands },
  },
  ...(count === undefined
    ? {}
    : {
        detail: {
          value: count,
          quantity: { unit: "/m³", label: "/m³", fraction_digits: 0 },
        },
      }),
});

// Monday 9 November 2026, mid-morning local time.
const now = new Date(2026, 10, 9, 10).getTime();
const dates = ["2026-11-09", "2026-11-10", "2026-11-11", "2026-11-12"];

const reading = (
  series: Record<string, { bands: ScaleBand[]; values: (number | null)[] }>
): OutlookReading => ({
  series: Object.keys(series).map((key) => ({
    key,
    name: key[0].toUpperCase() + key.slice(1),
  })),
  periods: dates.map((date, index) => ({
    date,
    cells: Object.fromEntries(
      Object.entries(series).flatMap(([key, { bands, values }]) => {
        const value = values[index];
        return value === null ? [] : [[key, cell(value, bands)]];
      })
    ),
  })),
  observed_at: "2026-11-09T10:00:00Z",
});

describe("the worst rule", () => {
  it("puts the higher concern above a higher band of a lower concern", () => {
    const drawn = drawOutlook(
      reading({
        tree: { bands: pollen, values: [3, 3, 3, 3] },
        ragweed: { bands: pollen, values: [1, 1, 4, 1] },
      }),
      now
    );
    expect(drawn.dayWorst.map((point) => point?.name)).toStrictEqual([
      "Tree",
      "Tree",
      "Ragweed",
      "Tree",
    ]);
    expect(drawn.worst).toMatchObject({ name: "Ragweed", words: "Very high" });
    expect(drawn.worst?.day.long).toBe("Wednesday");
  });

  it("compares bands of one concern by their share of their own scale", () => {
    // Pollen's top band of five sits higher on its scale than air's fifth of six.
    const drawn = drawOutlook(
      reading({
        air: { bands: air, values: [5, 5, 5, 5] },
        tree: { bands: pollen, values: [5, 1, 1, 1] },
      }),
      now
    );
    expect(drawn.dayWorst[0]).toMatchObject({ name: "Tree", words: "Extreme" });
    expect(drawn.dayWorst[1]).toMatchObject({ name: "Air" });
  });

  it("keeps the series listed first on a tie, and the earliest day", () => {
    const drawn = drawOutlook(
      reading({
        grass: { bands: pollen, values: [2, 4, 4, 2] },
        tree: { bands: pollen, values: [2, 4, 4, 2] },
      }),
      now
    );
    expect(drawn.dayWorst[1]).toMatchObject({ name: "Grass" });
    expect(drawn.worst?.day.long).toBe("Tuesday");
    const reversed = drawOutlook(
      reading({
        grass: { bands: pollen, values: [2, 4, 4, 2] },
        tree: { bands: pollen, values: [2, 4, 4, 2] },
      }),
      now,
      { series: ["tree", "grass"] }
    );
    expect(reversed.worst).toMatchObject({ name: "Tree" });
  });

  it("never counts an absent cell", () => {
    const drawn = drawOutlook(
      reading({
        tree: { bands: pollen, values: [null, 2, null, null] },
        mold: { bands: pollen, values: [null, null, null, null] },
      }),
      now
    );
    expect(drawn.dayWorst[0]).toBeUndefined();
    expect(drawn.worst).toMatchObject({ name: "Tree", words: "Moderate" });
    expect(worstOf([undefined, undefined])).toBeUndefined();
  });

  it("marks only elevated and high bands", () => {
    const drawn = drawOutlook(
      reading({
        tree: { bands: pollen, values: [1, 2, 4, 1] },
        bed: { bands: soil, values: [70, 5, 5, 70] },
      }),
      now
    );
    expect(drawn.dayWorst.map(concerning)).toStrictEqual([
      false,
      true,
      true,
      false,
    ]);
    // A normal band still outranks a neutral one, without earning a mark.
    expect(drawn.dayWorst[0]).toMatchObject({ name: "Tree", words: "Low" });
  });
});

describe("the peak line", () => {
  it("names the peak day, series, and band", () => {
    const drawn = drawOutlook(
      reading({ ragweed: { bands: pollen, values: [3, 4, 5, 4] } }),
      now
    );
    expect(peakOf(drawn.worst)).toMatchObject({
      kind: "peak",
      lead: { long: "Peaks Wednesday ·", short: "Peaks Wed ·" },
      name: "Ragweed",
      words: "Extreme",
      tone: "error",
    });
    expect(worstText(drawn.dayWorst[1])).toBe("worst: Ragweed, Very high");
    expect(peakOf(drawn.worst).text).toBe("Peaks Wednesday · Ragweed Extreme");
  });

  it("says today when the peak is today", () => {
    const drawn = drawOutlook(
      reading({ ragweed: { bands: pollen, values: [5, 4, 5, 4] } }),
      now
    );
    expect(peakOf(drawn.worst).text).toBe("Peaks today · Ragweed Extreme");
    expect(peakOf(drawn.worst)).toMatchObject({
      lead: { long: "Peaks today ·", short: "Peaks today ·" },
    });
  });

  it("says so when no day is elevated", () => {
    const drawn = drawOutlook(
      reading({
        tree: { bands: pollen, values: [1, 1, 1, 1] },
        bed: { bands: soil, values: [70, 30, 5, 70] },
      }),
      now
    );
    expect(peakOf(drawn.worst)).toStrictEqual({
      kind: "calm",
      text: "No elevated days",
    });
  });

  it("says there is no forecast when no shown series has a cell", () => {
    const drawn = drawOutlook(
      reading({ tree: { bands: pollen, values: [null, null, null, null] } }),
      now
    );
    expect(peakOf(drawn.worst)).toStrictEqual({
      kind: "none",
      text: "No forecast",
    });
    expect(worstText(drawn.dayWorst[0])).toBe("No forecast");
  });
});

describe("the shown days and series", () => {
  const data = reading({
    tree: { bands: pollen, values: [1, 2, 3, 4] },
    grass: { bands: pollen, values: [1, 1, 1, 5] },
  });

  it("drops days before the viewer's local today", () => {
    const tuesday = new Date(2026, 10, 10, 0, 1).getTime();
    const drawn = drawOutlook(data, tuesday);
    expect(drawn.days.map((day) => day.short)).toStrictEqual([
      "Today",
      "Wed",
      "Thu",
    ]);
    expect(drawn.days[1]).toMatchObject({ long: "Wednesday", dated: "Nov 11" });
    expect(drawn.rows[0].points?.[0].words).toBe("Moderate");
  });

  it("limits the days, and the peak with them", () => {
    const drawn = drawOutlook(data, now, { periods: 3 });
    expect(drawn.days).toHaveLength(3);
    expect(peakOf(drawn.worst).text).toBe("Peaks Wednesday · Tree High");
  });

  it("shows the configured series in order and keeps a missing one", () => {
    const drawn = drawOutlook(data, now, { series: ["grass", "birch"] });
    expect(drawn.rows.map((row) => row.name)).toStrictEqual(["Grass", "birch"]);
    expect(drawn.rows[1].points).toBeUndefined();
    expect(peakOf(drawn.worst).text).toBe("Peaks Thursday · Grass Extreme");
  });

  it("reads a cell's extent, value, and detail", () => {
    const counted = reading({ tree: { bands: pollen, values: [4, 1, 1, 1] } });
    counted.periods[0].cells.tree = cell(4, pollen, 930);
    counted.series[0].detailName = "Count";
    const [point] = drawOutlook(counted, now).rows[0].points ?? [];
    expect(point.band).toMatchObject({
      extent: "Level 4 of 5",
      valueText: "Level 4 of 5",
      detail: "Count 930 /m³",
      detailValue: "930 /m³",
      tone: "error",
    });
  });
});
