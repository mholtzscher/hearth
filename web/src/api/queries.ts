import { queryOptions } from "@tanstack/react-query";
import { z } from "zod";

import { apiFetch, ReadFailure } from "./client.ts";
import { coreRead } from "./core-read.ts";
import { entityDetailSchema } from "./entity-detail.ts";
import { scaleSchema } from "./scale.ts";
import type { Collection, Entity } from "./types.ts";

export type EntityListInput = Readonly<{
  deviceId: string | null;
  cursor: string | null;
  limit: 50;
}>;

export const entityListKey = (version: number, input: EntityListInput) =>
  [
    "core",
    version,
    "entities",
    "list",
    {
      deviceId: input.deviceId?.trim() || null,
      cursor: input.cursor || null,
      limit: input.limit,
    },
  ] as const;

export const readyKey = (version: number) =>
  ["core", version, "readyz"] as const;

// Collection State carries one value and separate presentation metadata.
const entityRow = entityDetailSchema.extend({
  state: entityDetailSchema.shape.state
    .unwrap()
    .omit({ canonical: true, display: true })
    .extend({ value: z.unknown() })
    .nullable(),
  quantities: z
    .record(
      z.string(),
      z.looseObject({
        unit: z.string(),
        label: z.string(),
        fraction_digits: z.number().int().min(0).max(100),
        range: z
          .object({ minimum: z.number(), maximum: z.number() })
          .optional(),
        scale: scaleSchema.optional(),
      })
    )
    .nullish()
    .transform((value) => value ?? undefined),
});

const entityList = z.looseObject({
  items: z.array(entityRow),
  next_cursor: z
    .string()
    .nullish()
    .transform((value) => value ?? undefined),
});
const readiness = z.object({ status: z.string() });

const decodeEntityList = (text: string): Collection<Entity> => {
  const result = entityList.safeParse(JSON.parse(text));
  if (!result.success) {
    throw new ReadFailure(
      "invalid-response",
      "Hearth returned an invalid Entity list.",
      result.error
    );
  }
  return result.data;
};

const decodeReadiness = (text: string) => {
  const result = readiness.safeParse(JSON.parse(text));
  if (!result.success) {
    throw new ReadFailure(
      "invalid-response",
      "Hearth returned an invalid readiness response.",
      result.error
    );
  }
  return result.data;
};

export const entityListOptions = (version: number, input: EntityListInput) => {
  const queryKey = entityListKey(version, input);
  return queryOptions({
    queryKey,
    queryFn: coreRead((signal) =>
      apiFetch(entityListPath(queryKey[4]), { signal }, decodeEntityList)
    ),
  });
};

const entityListPath = ({ limit, cursor, deviceId }: EntityListInput) =>
  `/v1/entities?limit=${limit}${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""}${deviceId ? `&device_id=${encodeURIComponent(deviceId)}` : ""}`;

// Core uses a bare readiness result for 503; proxy failures remain HTTP errors.
const decodeNotReady = (status: number, body: unknown) => {
  if (status !== 503) {
    return;
  }
  const result = readiness.safeParse(body);
  return result.data?.status === "not_ready" ? result.data : undefined;
};

export const readyOptions = (version: number) =>
  queryOptions({
    queryKey: readyKey(version),
    queryFn: coreRead((signal) =>
      apiFetch("/readyz", { signal }, decodeReadiness, decodeNotReady)
    ),
    refetchInterval: 10_000,
  });
