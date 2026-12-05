import type { Scale } from "../../bindings/quantity";
import type { MetricData, Resolved } from "../../bindings/types";
import type { Arrival } from "../observation";
import { cardStatus } from "../status";
import type { CardStatus, StatusEntry } from "../status";
import { bandIndex, numberWords, toneOf, valueWords } from "./scale";
import type { GaugeTone } from "./scale";

export interface GaugeReading {
  key: string;
  name: string;
  resource: Resolved<MetricData>;
}

/** Said on the meta line when a ready reading's Entity declares no scale. */
export const NO_SCALE = "No scale for this reading";

/** One reading, reduced to what a gauge draws and says. */
export interface DrawnGauge {
  key: string;
  name: string;
  status: CardStatus;
  /** The reading, absent while loading, missing, or never observed. */
  data?: MetricData;
  /** The reading's scale; a ready reading without one draws an empty bar. */
  scale?: Scale;
  /** The band holding the value. */
  index?: number;
  tone?: GaugeTone;
  /** The current band's words, or the plain value when there is no scale. */
  words?: string;
  /** The value as words, for the meta line and tooltip. */
  valueText?: string;
  /** The first status entry, which the meta line leads with. */
  entry?: StatusEntry;
  /** What a screen reader hears in place of the drawing. */
  sentence: string;
}

const statusSentence = (entry: StatusEntry): string =>
  entry.detail ? `${entry.text}. ${entry.detail}` : entry.text;

export const drawGauge = (reading: GaugeReading): DrawnGauge => {
  const status = cardStatus(reading.resource);
  const data = status.value === "empty" ? undefined : reading.resource.data;
  const scale = data?.scale;
  const base = {
    key: reading.key,
    name: reading.name,
    status,
    entry: status.entries[0],
  };
  const heard = (said: string) =>
    [`${reading.name}: ${said}`, ...status.entries.map(statusSentence)].join(
      ", "
    );
  if (!data) {
    return { ...base, sentence: heard("no value") };
  }
  if (!scale) {
    const words = numberWords(data.value, data.format);
    return {
      ...base,
      data,
      words,
      valueText: NO_SCALE,
      sentence: heard(`${words}, ${NO_SCALE.toLowerCase()}`),
    };
  }
  const index = bandIndex(scale, data.value);
  const band = scale.bands[index];
  const valueText = valueWords(scale, data.value, data.format);
  return {
    ...base,
    data,
    scale,
    index,
    tone: toneOf(band),
    words: band.words,
    valueText,
    sentence: heard(`${band.words}, ${valueText}`),
  };
};

/** A new reading or band is an arrival; the afterglow waits for an eligible Entity. */
export const arrivalOf = (drawn: DrawnGauge): Arrival | undefined =>
  drawn.data
    ? {
        updatedAt: drawn.data.observed_at,
        shown: drawn.scale
          ? `${drawn.words ?? ""} ${drawn.valueText ?? ""}`
          : (drawn.words ?? ""),
        eligible: drawn.status.glows,
      }
    : undefined;
