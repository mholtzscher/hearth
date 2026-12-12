// @vitest-environment node
import { describe, expect, it } from "vitest";

import { outlookType } from "../views/cards/outlook/schema";
import {
  currentScales,
  historyScales,
  outlookSummary,
} from "./outlook-summary.ts";

const bands = [
  { from: 1, words: "Low", concern: "normal" },
  { from: 2, words: "Moderate", concern: "elevated" },
  { from: 3, words: "High", concern: "elevated" },
  { from: 4, words: "Very high", concern: "high" },
  { from: 5, words: "Extreme", concern: "high" },
] as const;
const written = { kind: "category" as const, bands: [...bands] };
const support = (scale: object = written) => ({
  state: {
    series: [
      { key: "tree", name: "Tree Pollen", scale },
      { key: "ragweed", name: "Ragweed Pollen", scale },
    ],
  },
});
// 2026-11-09 is a Monday.
const state = (...values: Record<string, number>[]) => ({
  periods: values.map((day, index) => ({
    date: `2026-11-${String(9 + index).padStart(2, "0")}`,
    values: day,
  })),
});
const summary = (value: unknown, declared = support()) =>
  outlookSummary(
    outlookType,
    value,
    declared,
    historyScales(declared, undefined)
  );

describe(outlookSummary, () => {
  it("names the day count and the worst series, band, and day", () => {
    expect(
      summary(
        state(
          { tree: 3, ragweed: 2 },
          {},
          { tree: 4 },
          { ragweed: 5 },
          { tree: 1 }
        )
      )
    ).toBe("5 days · worst: Ragweed Pollen Extreme, Thu");
  });

  it("ranks concern before band position", () => {
    const declared = {
      state: {
        series: [
          { key: "tree", name: "Tree Pollen", scale: written },
          {
            key: "ragweed",
            name: "Ragweed Pollen",
            scale: {
              kind: "category" as const,
              bands: [
                { from: 1, words: "Fine", concern: "normal" as const },
                { from: 2, words: "Severe", concern: "high" as const },
                { from: 3, words: "Odd", concern: "neutral" as const },
              ],
            },
          },
        ],
      },
    };
    expect(summary(state({ tree: 3, ragweed: 2 }), declared)).toBe(
      "1 day · worst: Ragweed Pollen Severe, Mon"
    );
  });

  it("breaks a concern tie by band position, then by the earliest day", () => {
    expect(summary(state({ tree: 4 }, { tree: 5 }, { ragweed: 5 }))).toBe(
      "3 days · worst: Tree Pollen Extreme, Tue"
    );
  });

  it("expands a standard scale from a current cell, and names no worst without one", () => {
    const declared = support({ standard: "who_uv" });
    const value = state({ tree: 7 });
    const quantities = {
      "/periods/0/values/tree": {
        unit: "index",
        label: "",
        fraction_digits: 0,
        scale: {
          kind: "continuous" as const,
          standard: "who_uv",
          bands: [
            { from: 0, words: "Low", concern: "normal" as const },
            { from: 6, words: "High", concern: "elevated" as const },
          ],
        },
      },
    };
    const expected = "1 day · worst: Tree Pollen High, Mon";
    expect(
      outlookSummary(outlookType, value, declared, currentScales(quantities))
    ).toBe(expected);
    expect(
      outlookSummary(
        outlookType,
        value,
        declared,
        historyScales(declared, quantities)
      )
    ).toBe(expected);
    expect(summary(value, declared)).toBe("1 day from Mon, Nov 9");
  });

  it("dates an outlook without values and leaves other values to the caller", () => {
    expect(summary(state({}, {}))).toBe("2 days from Mon, Nov 9");
    expect(summary({ periods: [] })).toBeNull();
    expect(summary("garbage")).toBeNull();
    expect(
      outlookSummary("hearth.temperature/v1", 1, {}, currentScales({}))
    ).toBeNull();
  });
});
