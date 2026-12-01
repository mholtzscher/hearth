import type { Scale, ScaleBand, ScaleConcern } from "../../bindings/quantity";
import type { NumericFormat } from "../../bindings/types";

/** How a band reads on a card: the concern, as a tone with words beside it. */
export type GaugeTone = "ok" | "warn" | "error" | "neutral";

const tones: Record<ScaleConcern, GaugeTone> = {
  normal: "ok",
  elevated: "warn",
  high: "error",
  neutral: "neutral",
};

export const toneOf = (band: ScaleBand): GaugeTone => tones[band.concern];

/** The band holding a value; values below the first band belong to it. */
export const bandIndex = (scale: Scale, value: number): number =>
  Math.max(
    0,
    scale.bands.findLastIndex((band) => band.from <= value)
  );

/**
 * Where a value sits along the scale, 0–1, when every band takes an equal
 * share of the width. A category sits at its band's centre. A continuous
 * value interpolates within its band, so a narrow band such as PM2.5's Good
 * stays readable; the last band spans to the reading's maximum when known,
 * else as far as the band before it did.
 */
export const position = (
  scale: Scale,
  value: number,
  maximum?: number
): number => {
  const { bands } = scale;
  const index = bandIndex(scale, value);
  if (scale.kind === "category") {
    return (index + 0.5) / bands.length;
  }
  const start = bands[index].from;
  const next = bands[index + 1];
  let end = next?.from;
  if (end === undefined) {
    const previous = bands[index - 1];
    end =
      maximum !== undefined && maximum > start
        ? maximum
        : start + (previous ? start - previous.from : 1);
  }
  const within = Math.min(1, Math.max(0, (value - start) / (end - start)));
  return Math.min(1, Math.max(0, (index + within) / bands.length));
};

const withUnit = (text: string, format: NumericFormat): string =>
  format.unit_label ? `${text} ${format.unit_label}` : text;

/** The reading's number and unit, as a Metric shows it. */
export const numberWords = (value: number, format: NumericFormat): string =>
  withUnit(value.toFixed(format.fraction_digits), format);

/** A category band's level against the scale's top level: "Level 4 of 5". */
const levelWords = (scale: Scale, index: number): string =>
  `Level ${scale.bands[index].from} of ${scale.bands.at(-1)?.from}`;

/** The reading as words: "Level 4 of 5" for a category, the number and unit otherwise. */
export const valueWords = (
  scale: Scale,
  value: number,
  format: NumericFormat
): string =>
  scale.kind === "category"
    ? levelWords(scale, bandIndex(scale, value))
    : numberWords(value, format);

const threshold = (value: number, format: NumericFormat): string =>
  new Intl.NumberFormat(undefined, {
    maximumFractionDigits: format.fraction_digits,
  }).format(value);

/**
 * A band's extent as words: "51–100", "9.1–35.4 µg/m³", "301 and above", or
 * "Level 3 of 6". A band ends one display step below the next band's start, so
 * standards read as published: US AQI Good is 0–50, not 0–51.
 */
export const extentWords = (
  scale: Scale,
  index: number,
  format: NumericFormat
): string => {
  const { bands } = scale;
  if (scale.kind === "category") {
    return levelWords(scale, index);
  }
  const { from } = bands[index];
  const start = threshold(from, format);
  const next = bands[index + 1];
  if (!next) {
    return withUnit(`${start} and above`, format);
  }
  const end = Math.max(from, next.from - 10 ** -format.fraction_digits);
  return withUnit(
    end > from ? `${start}–${threshold(end, format)}` : start,
    format
  );
};
