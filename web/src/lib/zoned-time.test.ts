// @vitest-environment node
import { describe, expect, it } from "vitest";

import { untilZonedMidnight } from "./zoned-time";

const hours = (ms: number) => ms / 3_600_000;

describe(untilZonedMidnight, () => {
  it("counts the short day when the clocks go forward", () => {
    // 00:30 EST on 2026-03-08; 02:00 becomes 03:00, so midnight is 22.5h away.
    expect(
      hours(
        untilZonedMidnight(
          Date.parse("2026-03-08T05:30:00Z"),
          "America/New_York"
        )
      )
    ).toBe(22.5);
  });

  it("counts the long day when the clocks go back", () => {
    // 00:30 EDT on 2026-11-01; 02:00 becomes 01:00, so midnight is 24.5h away.
    expect(
      hours(
        untilZonedMidnight(
          Date.parse("2026-11-01T04:30:00Z"),
          "America/New_York"
        )
      )
    ).toBe(24.5);
  });

  it("counts an ordinary day", () => {
    // 18:15 EST on 2026-11-07.
    expect(
      hours(
        untilZonedMidnight(
          Date.parse("2026-11-07T23:15:00Z"),
          "America/New_York"
        )
      )
    ).toBe(5.75);
  });

  it("counts a zone without daylight saving", () => {
    // 21:00 JST on 2026-03-08.
    expect(
      hours(
        untilZonedMidnight(Date.parse("2026-03-08T12:00:00Z"), "Asia/Tokyo")
      )
    ).toBe(3);
  });

  it("uses the device's zone when the household's is unknown", () => {
    const now = Date.parse("2026-06-15T10:20:30.250Z");
    const midnight = new Date(now);
    midnight.setHours(24, 0, 0, 0);
    expect(untilZonedMidnight(now, undefined)).toBe(midnight.getTime() - now);
  });

  it("waits at least a second", () => {
    expect(
      untilZonedMidnight(
        Date.parse("2026-11-08T04:59:59.900Z"),
        "America/New_York"
      )
    ).toBe(1000);
  });
});
