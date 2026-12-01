import { describe, expect, it } from "vitest";

import type { Scale } from "../../bindings/quantity";
import { bandIndex, extentWords, position, toneOf, valueWords } from "./scale";

const pollen: Scale = {
  kind: "category",
  bands: [
    { from: 1, words: "Low", concern: "normal" },
    { from: 2, words: "Moderate", concern: "elevated" },
    { from: 3, words: "High", concern: "elevated" },
    { from: 4, words: "Very high", concern: "high" },
    { from: 5, words: "Extreme", concern: "high" },
  ],
};
const aqi: Scale = {
  kind: "continuous",
  standard: "us_aqi",
  bands: [
    { from: 0, words: "Good", concern: "normal" },
    { from: 50, words: "Moderate", concern: "elevated" },
    { from: 100, words: "Unhealthy for sensitive groups", concern: "elevated" },
    { from: 150, words: "Unhealthy", concern: "high" },
    { from: 200, words: "Very unhealthy", concern: "high" },
    { from: 300, words: "Hazardous", concern: "high" },
  ],
};
const whole = { unit_label: "", fraction_digits: 0 };

describe("scale geometry", () => {
  it("places a value in the band that starts at or below it", () => {
    expect(bandIndex(pollen, 4)).toBe(3);
    expect(bandIndex(aqi, 112)).toBe(2);
    expect(bandIndex(aqi, 100)).toBe(2);
    expect(bandIndex(aqi, 99.9)).toBe(1);
  });

  it("keeps values below the first band in it and above the last in the last", () => {
    expect(bandIndex(aqi, -5)).toBe(0);
    expect(bandIndex(aqi, 900)).toBe(5);
  });

  it("centres a category in its band", () => {
    expect(position(pollen, 1)).toBeCloseTo(0.1);
    expect(position(pollen, 4)).toBeCloseTo(0.7);
  });

  it("interpolates a continuous value within its equal-width band", () => {
    expect(position(aqi, 112)).toBeCloseTo((2 + 12 / 50) / 6);
    expect(position(aqi, 50)).toBeCloseTo(1 / 6);
  });

  it("spans the last band to the reading's maximum, else as far as the band before", () => {
    expect(position(aqi, 400, 500)).toBeCloseTo((5 + 100 / 200) / 6);
    expect(position(aqi, 350)).toBeCloseTo((5 + 50 / 100) / 6);
  });

  it("clamps to the ends of the scale", () => {
    expect(position(aqi, -40)).toBe(0);
    expect(position(aqi, 9000, 500)).toBe(1);
  });

  it("maps concern to tone", () => {
    expect(aqi.bands.map((band) => toneOf(band))).toStrictEqual([
      "ok",
      "warn",
      "warn",
      "error",
      "error",
      "error",
    ]);
    expect(toneOf({ from: 0, words: "Dry", concern: "neutral" })).toBe(
      "neutral"
    );
  });

  it("words the value", () => {
    expect(valueWords(pollen, 4, whole)).toBe("Level 4 of 5");
    expect(valueWords(aqi, 112, whole)).toBe("112");
    expect(
      valueWords(aqi, 6.24, { unit_label: "µg/m³", fraction_digits: 1 })
    ).toBe("6.2 µg/m³");
  });

  it("words each band's extent", () => {
    expect(extentWords(pollen, 2, whole)).toBe("Level 3 of 5");
    expect(extentWords(aqi, 1, whole)).toBe("50–100");
    expect(extentWords(aqi, 5, whole)).toBe("300 and above");
    expect(
      extentWords(aqi, 1, { unit_label: "µg/m³", fraction_digits: 1 })
    ).toBe("50–100 µg/m³");
  });
});
