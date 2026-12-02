import { z } from "zod";

import { scaleSchema } from "../../api/scale";
import type { Scale, ScaleConcern } from "../../api/scale";
import type { Entity } from "../../api/types";
import { bandIndex } from "../views/cards/gauge/scale";
import { outlookType } from "../views/cards/outlook/schema";
import { localDay } from "./forecast-summary.ts";

const stateSchema = z.object({
  periods: z
    .array(
      z.object({ date: z.string(), values: z.record(z.string(), z.number()) })
    )
    .min(1),
});
const supportSchema = z.object({
  state: z.object({
    series: z.array(
      z.object({
        key: z.string(),
        name: z.string(),
        scale: z.union([scaleSchema, z.object({ standard: z.string() })]),
      })
    ),
  }),
});

/** The scale that reads one cell's value, in that value's unit. */
export type OutlookScales = (period: number, key: string) => Scale | undefined;

/** Current display State: Core delivers each cell's scale beside it. */
export const currentScales =
  (quantities: Entity["quantities"]): OutlookScales =>
  (period, key) =>
    quantities?.[`/periods/${period}/values/${key}`]?.scale;

/**
 * History values are canonical. Support writes its bands in the canonical unit;
 * a standard is only named there, so its bands come from a current cell that
 * Core expanded. The standards' units are the same in every unit system.
 */
export const historyScales = (
  support: Entity["support"] | undefined,
  quantities: Entity["quantities"]
): OutlookScales => {
  const parsed = supportSchema.safeParse(support);
  const declared = new Map(
    parsed.data?.state.series.map((series) => [series.key, series.scale])
  );
  return (_period, key) => {
    const scale = declared.get(key);
    if (!scale || "bands" in scale) {
      return scale;
    }
    return Object.entries(quantities ?? {}).find(
      ([path, quantity]) =>
        path.endsWith(`/values/${key}`) &&
        quantity.scale?.standard === scale.standard
    )?.[1].scale;
  };
};

const concernRank: Record<ScaleConcern, number> = {
  neutral: 0,
  normal: 1,
  elevated: 2,
  high: 3,
};

interface Worst {
  concern: number;
  /** The band's place along its own scale, so scales of different lengths compare. */
  position: number;
  name: string;
  words: string;
  day: Date;
}

const outranks = (a: Worst, b: Worst | undefined): boolean =>
  !b ||
  a.concern > b.concern ||
  (a.concern === b.concern && a.position > b.position);

/**
 * The highest concern, then the highest band position, then the earliest day.
 * Null when any value cannot be read against a scale, since the rest alone
 * could not be called the worst.
 */
const worstCell = (
  periods: z.infer<typeof stateSchema>["periods"],
  series: z.infer<typeof supportSchema>["state"]["series"],
  scales: OutlookScales
): Worst | null => {
  let worst: Worst | undefined;
  for (const [index, period] of periods.entries()) {
    const day = localDay(period.date);
    for (const { key, name } of series) {
      if (!Object.hasOwn(period.values, key)) {
        continue;
      }
      const scale = scales(index, key);
      if (!scale || !day) {
        return null;
      }
      const at = bandIndex(scale, period.values[key]);
      const band = scale.bands[at];
      const cell: Worst = {
        concern: concernRank[band.concern],
        position: (at + 0.5) / scale.bands.length,
        name,
        words: band.words,
        day,
      };
      if (outranks(cell, worst)) {
        worst = cell;
      }
    }
  }
  return worst ?? null;
};

/**
 * A one-line description of an outlook snapshot, such as
 * "5 days · worst: Ragweed Extreme, Thu", or "5 days from Mon, Nov 9" when no
 * worst cell can be named. Null for other types and malformed values.
 */
export const outlookSummary = (
  type: string | undefined,
  value: unknown,
  support: Entity["support"] | undefined,
  scales: OutlookScales
): string | null => {
  if (type !== outlookType) {
    return null;
  }
  const state = stateSchema.safeParse(value);
  if (!state.success) {
    return null;
  }
  const { periods } = state.data;
  const first = localDay(periods[0].date);
  if (!first) {
    return null;
  }
  const days = `${periods.length} ${periods.length === 1 ? "day" : "days"}`;
  const parsed = supportSchema.safeParse(support);
  const worst = parsed.success
    ? worstCell(periods, parsed.data.state.series, scales)
    : null;
  if (!worst) {
    const from = new Intl.DateTimeFormat("en-US", {
      weekday: "short",
      month: "short",
      day: "numeric",
    }).format(first);
    return `${days} from ${from}`;
  }
  const weekday = new Intl.DateTimeFormat("en-US", {
    weekday: "short",
  }).format(worst.day);
  return `${days} · worst: ${worst.name} ${worst.words}, ${weekday}`;
};
