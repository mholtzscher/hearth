import { z } from "zod";

import { ApiError } from "../../../api/client";
import { outlookType } from "../cards/outlook/schema";
import { useRead } from "../data/provider";
import { entityBody, entityMetadata, entityStateRequest } from "./entity";
import { calendarDate } from "./forecast";
import type { Quantity, Scale } from "./quantity";
import type { EntitySource, Resolved } from "./types";

const support = z.object({
  state: z.object({
    series: z
      .array(
        z.object({
          key: z.string(),
          name: z.string(),
          detail: z.object({ name: z.string() }).optional(),
        })
      )
      .min(1)
      .max(8),
  }),
});
const byKey = z.record(z.string(), z.number());
const state = z.object({
  periods: z
    .array(
      z.strictObject({
        date: calendarDate,
        values: byKey,
        details: byKey.optional(),
      })
    )
    .min(1)
    .max(8),
});

export interface OutlookSeries {
  key: string;
  name: string;
  detailName?: string;
}
export interface OutlookCell {
  value: number;
  quantity: Quantity & { scale: Scale };
  detail?: { value: number; quantity: Quantity };
}
export interface OutlookReading {
  /** In support order. */
  series: OutlookSeries[];
  periods: { date: string; cells: Record<string, OutlookCell> }[];
  observed_at: string;
}

const metadataAt = (
  quantities: Record<string, Quantity> | undefined,
  path: string
): Quantity => {
  const quantity = quantities?.[path];
  if (!quantity) {
    throw new Error("Missing outlook quantity metadata");
  }
  return quantity;
};

/** Metadata is attached by each period's original index; absent cells stay absent. */
const readPeriods = (
  periods: z.infer<typeof state>["periods"],
  quantities: Record<string, Quantity> | undefined
): OutlookReading["periods"] =>
  periods.map((period, index) => {
    const details = new Map(
      Object.entries(period.details ?? {}).map(([key, value]) => [
        key,
        {
          value,
          quantity: metadataAt(quantities, `/periods/${index}/details/${key}`),
        },
      ])
    );
    const cells = Object.fromEntries(
      Object.entries(period.values).map(([key, value]) => {
        const quantity = metadataAt(
          quantities,
          `/periods/${index}/values/${key}`
        );
        const { scale } = quantity;
        if (!scale) {
          throw new Error("Missing outlook scale");
        }
        const detail = details.get(key);
        const cell: OutlookCell = {
          value,
          quantity: { ...quantity, scale },
          ...(detail ? { detail } : {}),
        };
        return [key, cell];
      })
    );
    return { date: period.date, cells };
  });

const readOutlook = (
  raw: unknown,
  source: EntitySource,
  error: Error | undefined,
  missing: boolean
): Resolved<OutlookReading> => {
  const entity = entityBody.parse(raw);
  if (entity.id !== source.entity_id || entity.type !== outlookType) {
    throw new Error("Entity identity/type mismatch");
  }
  const metadata = entityMetadata(entity, source);
  if (!entity.state) {
    return {
      status: missing ? "missing" : "unobserved",
      metadata,
      refreshFailed: !!error,
      error: error?.message,
    };
  }
  const data: OutlookReading = {
    series: support.parse(entity.support).state.series.map((series) => ({
      key: series.key,
      name: series.name,
      ...(series.detail ? { detailName: series.detail.name } : {}),
    })),
    periods: readPeriods(
      state.parse(entity.state.value).periods,
      entity.quantities
    ),
    observed_at: entity.state.observed_at,
  };
  return {
    status: missing ? "missing" : "ready",
    metadata,
    data,
    refreshFailed: !!error,
    error: error?.message,
  };
};

const pendingStatus = (
  missing: boolean,
  error: Error | undefined
): Resolved<OutlookReading>["status"] => {
  if (missing) {
    return "missing";
  }
  return error ? "error" : "loading";
};

/** Read the whole outlook State from the shared Entity cache. */
export const useOutlook = (source: EntitySource): Resolved<OutlookReading> => {
  const snapshot = useRead(entityStateRequest(source));
  const { error } = snapshot;
  const missing = error instanceof ApiError && error.status === 404;
  if (snapshot.data === undefined) {
    return {
      status: pendingStatus(missing, error),
      error:
        error instanceof z.ZodError
          ? "The resource returned incompatible data."
          : error?.message,
    };
  }
  try {
    return readOutlook(snapshot.data, source, error, missing);
  } catch {
    return {
      status: "error",
      error: "The resource returned incompatible data.",
    };
  }
};
