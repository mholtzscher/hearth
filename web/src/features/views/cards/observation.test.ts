// @vitest-environment node
import { describe, expect, it } from "vitest";

import { observationAge } from "./observation";

const observed = "2026-11-05T22:00:00Z";
const at = (minutes: number) => Date.parse(observed) + minutes * 60_000;
describe("Observation", () => {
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
});
