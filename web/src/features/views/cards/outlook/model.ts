import type { OutlookCell, OutlookReading } from "../../bindings/outlook";
import { quantityFormat } from "../../bindings/quantity";
import type { Scale, ScaleBand } from "../../bindings/quantity";
import { localDate, upcomingDays } from "../forecast/upcoming";
import {
  bandIndex,
  extentWords,
  numberWords,
  toneOf,
  valueWords,
} from "../gauge/scale";
import type { GaugeTone } from "../gauge/scale";
import { isConcerning, outranks, severityOf } from "./worst";
import type { Severity } from "./worst";

export interface OutlookDay {
  index: number;
  date: string;
  today: boolean;
  /** "Today" or "Wed". */
  short: string;
  /** "Today" or "Wednesday". */
  long: string;
  /** "Nov 11". */
  dated: string;
}

/** What a present cell forecasts, read against its own scale. */
export interface OutlookBand {
  scale: Scale;
  band: ScaleBand;
  tone: GaugeTone;
  severity: Severity;
  value: number;
  /** The series' declared maximum, which ends a continuous scale's last band. */
  maximum?: number;
  /** "51–100" or "Level 3 of 6". */
  extent: string;
  /** "Level 4 of 5" or "134". */
  valueText: string;
  /** "Count 930 /m³". */
  detail?: string;
  /** "930 /m³". */
  detailValue?: string;
}

/** One series on one day; `band` is absent when the day has no cell for it. */
export interface OutlookPoint {
  key: string;
  name: string;
  day: OutlookDay;
  /** The band's words, or "No forecast". */
  words: string;
  band?: OutlookBand;
}

export interface OutlookRow {
  key: string;
  name: string;
  /** Absent when the Entity's support does not declare the configured series. */
  points?: OutlookPoint[];
}

export interface DrawnOutlook {
  days: OutlookDay[];
  rows: OutlookRow[];
  /** Each day's worst cell, by day index. */
  dayWorst: (OutlookPoint | undefined)[];
  /** The worst cell of the shown days, whatever its concern. */
  worst?: OutlookPoint;
}

export const NO_FORECAST = "No forecast";

const weekday = (date: string, style: "short" | "long"): string =>
  new Intl.DateTimeFormat("en-US", { weekday: style }).format(
    new Date(`${date}T12:00:00`)
  );
const monthDay = (date: string): string =>
  new Intl.DateTimeFormat("en-US", { month: "short", day: "numeric" }).format(
    new Date(`${date}T12:00:00`)
  );

const bandOf = (
  cell: OutlookCell,
  detailName: string | undefined
): OutlookBand => {
  const { scale } = cell.quantity;
  const format = quantityFormat(cell.quantity);
  const index = bandIndex(scale, cell.value);
  const band = scale.bands[index];
  const detailValue = cell.detail
    ? numberWords(cell.detail.value, quantityFormat(cell.detail.quantity))
    : undefined;
  return {
    scale,
    band,
    tone: toneOf(band),
    severity: severityOf(scale, index),
    value: cell.value,
    maximum: cell.quantity.range?.maximum,
    extent: extentWords(scale, index, format),
    valueText: valueWords(scale, cell.value, format),
    ...(detailValue
      ? { detailValue, detail: `${detailName ?? "Detail"} ${detailValue}` }
      : {}),
  };
};

/**
 * The worst of several cells: the highest concern, then the highest share of
 * the way up the band's own scale. A tie keeps the first cell offered, so rows
 * win in listed order and days in date order. Absent cells never count.
 */
export const worstOf = (
  points: (OutlookPoint | undefined)[]
): OutlookPoint | undefined => {
  let found: OutlookPoint | undefined;
  for (const point of points) {
    if (point?.band && outranks(point.band.severity, found?.band?.severity)) {
      found = point;
    }
  }
  return found;
};

/** True when a cell's band is elevated or high: the days a tab underlines. */
export const concerning = (point: OutlookPoint | undefined): boolean =>
  point?.band !== undefined && isConcerning(point.band.severity);

/** "worst: Ragweed Pollen, Extreme", for a day's tab; "No forecast" without a cell. */
export const worstText = (point: OutlookPoint | undefined): string =>
  point ? `worst: ${point.name}, ${point.words}` : NO_FORECAST;

/**
 * The one line that names the week, as the parts the card draws: "Peaks
 * Wednesday ·", the series, and its band words. A week whose worst cell is
 * normal or neutral is calm, and one with no cell has no forecast.
 */
export type OutlookPeak =
  | {
      kind: "peak";
      day: OutlookDay;
      /** "Peaks Wednesday ·", and "Peaks Wed ·" for a narrow card. */
      lead: { long: string; short: string };
      name: string;
      words: string;
      tone: GaugeTone;
      /** The whole line: "Peaks Wednesday · Ragweed Pollen Extreme". */
      text: string;
    }
  | { kind: "calm" | "none"; text: string };

export const peakOf = (worst: OutlookPoint | undefined): OutlookPeak => {
  if (!worst?.band) {
    return { kind: "none", text: NO_FORECAST };
  }
  if (!concerning(worst)) {
    return { kind: "calm", text: "No elevated days" };
  }
  const { day, name, words } = worst;
  const lead = {
    long: `Peaks ${day.today ? "today" : day.long} ·`,
    short: `Peaks ${day.today ? "today" : day.short} ·`,
  };
  return {
    kind: "peak",
    day,
    lead,
    name,
    words,
    tone: worst.band.tone,
    text: `${lead.long} ${name} ${words}`,
  };
};

/**
 * The card's days and rows: days from the viewer's local today on, up to
 * `periods`, and the configured series in their order (every series in
 * support order by default).
 */
export const drawOutlook = (
  reading: OutlookReading,
  now: number,
  options: { series?: string[]; periods?: number } = {}
): DrawnOutlook => {
  const today = localDate(now);
  const periods = upcomingDays(reading.periods, now, options.periods ?? 8);
  const days: OutlookDay[] = periods.map((period, index) => {
    const isToday = period.date === today;
    return {
      index,
      date: period.date,
      today: isToday,
      short: isToday ? "Today" : weekday(period.date, "short"),
      long: isToday ? "Today" : weekday(period.date, "long"),
      dated: monthDay(period.date),
    };
  });
  const declared = new Map(
    reading.series.map((series) => [series.key, series])
  );
  const keys = options.series ?? reading.series.map((series) => series.key);
  const rows: OutlookRow[] = keys.map((key) => {
    const series = declared.get(key);
    if (!series) {
      return { key, name: key };
    }
    return {
      key,
      name: series.name,
      points: periods.map((period, index): OutlookPoint => {
        const cell = period.cells[key];
        const band = cell ? bandOf(cell, series.detailName) : undefined;
        return {
          key,
          name: series.name,
          day: days[index],
          words: band?.band.words ?? NO_FORECAST,
          band,
        };
      }),
    };
  });
  const dayWorst = days.map((day) =>
    worstOf(rows.map((row) => row.points?.[day.index]))
  );
  return { days, rows, dayWorst, worst: worstOf(dayWorst) };
};

/** Every band and detail the card can show, so a refresh that changes one counts as a change. */
export const shownOutlook = (drawn: DrawnOutlook): string =>
  JSON.stringify(
    drawn.rows.map((row) => [
      row.name,
      row.points?.map((point) => [
        point.day.date,
        point.words,
        point.band?.valueText,
        point.band?.detailValue,
      ]),
    ])
  );
