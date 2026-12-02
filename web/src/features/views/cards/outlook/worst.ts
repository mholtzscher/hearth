import type { Scale, ScaleConcern } from "../../bindings/quantity";

const concernRank: Record<ScaleConcern, number> = {
  neutral: 0,
  normal: 1,
  elevated: 2,
  high: 3,
};

/** How bad a band is, comparable across scales of different lengths. */
export interface Severity {
  concern: number;
  /** The band's place along its own scale, 0–1. */
  position: number;
}

export const severityOf = (scale: Scale, index: number): Severity => ({
  concern: concernRank[scale.bands[index].concern],
  position: (index + 0.5) / scale.bands.length,
});

/**
 * True when `a` is strictly worse than `b`: the higher concern, then the
 * higher share of the way up its own scale. Ties keep `b`, so the first
 * candidate offered wins.
 */
export const outranks = (a: Severity, b: Severity | undefined): boolean =>
  !b ||
  a.concern > b.concern ||
  (a.concern === b.concern && a.position > b.position);

/** Only an elevated or high band is worth a mark. */
export const isConcerning = (severity: Severity): boolean =>
  severity.concern >= concernRank.elevated;
