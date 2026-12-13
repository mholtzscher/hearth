import { queryOptions } from "@tanstack/react-query";
import { z } from "zod";

import { ReadFailure } from "./client.ts";
import { coreRead } from "./core-read.ts";
import { entityDetailSchema } from "./entity-detail.ts";
import { fetchAllCollectionPages } from "./pagination.ts";
import type { Device, Entity } from "./types.ts";

// Only the fields used for names, units and Automation trigger wording.
const entities = z.array(
  entityDetailSchema
    .pick({ id: true, name: true, device_id: true, type: true, support: true })
    .extend({
      quantities: z
        .record(z.string(), z.object({ unit: z.string(), label: z.string() }))
        .nullish(),
    })
);
const namedRow = z.object({ id: z.string(), name: z.string() });

export const readCollection = <T>(path: string, rows: z.ZodType) =>
  coreRead(async (signal) => {
    const collection = await fetchAllCollectionPages<T>(path, signal);
    const result = rows.safeParse(collection.items);
    if (!result.success) {
      throw new ReadFailure(
        "invalid-response",
        `Hearth returned invalid rows for ${path}.`,
        result.error
      );
    }
    return collection;
  });

export const allEntitiesOptions = (version: number) =>
  queryOptions({
    queryKey: ["core", version, "entities", "list", "all"],
    queryFn: readCollection<Entity>("/v1/entities", entities),
  });

export const allDevicesOptions = (version: number) =>
  queryOptions({
    queryKey: ["core", version, "devices", "list", "all"],
    queryFn: readCollection<Device>("/v1/devices", z.array(namedRow)),
  });

export const allNotificationDestinationsOptions = (version: number) =>
  queryOptions({
    queryKey: ["core", version, "notification-destinations", "list", "all"],
    queryFn: readCollection<z.infer<typeof namedRow>>(
      "/v1/notification-destinations",
      z.array(namedRow)
    ),
  });
