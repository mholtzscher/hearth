import { queryOptions, skipToken } from "@tanstack/react-query";
import type { QueryClient } from "@tanstack/react-query";
import { z } from "zod";

import { apiFetch } from "./client.ts";
import { coreRead } from "./core-read.ts";
import { decodeEntityDetail, entityDetailSchema } from "./entity-detail.ts";
import { refreshAfterEdit } from "./query-client.ts";
import type { Collection, Device } from "./types.ts";

type Naming = Pick<Device, "name" | "adapter_name" | "name_override">;

const cursorSchema = z
  .string()
  .nullish()
  .transform((value) => value ?? undefined);

const collection = <T>(row: z.ZodType<T>) => {
  const schema = z.object({ items: z.array(row), next_cursor: cursorSchema });
  return (text: string): Collection<T> => schema.parse(JSON.parse(text));
};

const device = z.looseObject({
  id: z.string(),
  name: z.string(),
  kind: z.string(),
  adapter_name: z.string().optional(),
  name_override: z.string().nullable().optional(),
});

const deviceDetail = device.extend({
  entities: z.array(
    entityDetailSchema.extend({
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
          })
        )
        .nullish()
        .transform((value) => value ?? undefined),
    })
  ),
  next_entity_cursor: cursorSchema,
});

const decodeDevices = collection(device);
const decodeCommands = collection(
  z.object({
    id: z.string(),
    operation: z.string(),
    parameters: z.unknown(),
    status: z.string(),
    failure_code: z.string().nullish(),
    requested_at: z.string(),
  })
);
const decodeAvailability = collection(
  z.object({
    status: z.string(),
    source: z.string(),
    reason: z.object({ code: z.string() }).nullish(),
    observed_at: z.string(),
  })
);
const decodeEvents = collection(
  z.object({
    event_id: z.string(),
    name: z.string(),
    disposition: z.string(),
    rejection_code: z.string().nullish(),
    emitted_at: z.string(),
    received_at: z.string(),
    recorded_at: z.string(),
  })
);
const decodeStates = collection(
  z.object({
    observation_id: z.string(),
    value: z.unknown().optional(),
    disposition: z.string(),
    rejection_code: z.string().optional(),
    adapter_received_at: z.string(),
    source_updated_at: z.string().optional(),
    observed_at: z.string(),
  })
);

const read = <T>(path: string, decode: (text: string) => T) =>
  coreRead((signal) => apiFetch(path, { signal }, decode));

const page = (cursor?: string) => ({ limit: 50, cursor: cursor ?? null });

const pageSearch = ({ limit, cursor }: ReturnType<typeof page>) =>
  `limit=${limit}${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""}`;

export const deviceListOptions = (version: number, cursor?: string) => {
  const input = page(cursor);
  return queryOptions({
    queryKey: ["core", version, "devices", "list", input],
    queryFn: read(`/v1/devices?${pageSearch(input)}`, decodeDevices),
  });
};

const deviceKey = (version: number, id: string | null) =>
  ["core", version, "devices", "detail", id] as const;

export const deviceDetailOptions = (version: number, id: string | null) => {
  const entityLimit = 200;
  return queryOptions({
    queryKey: [...deviceKey(version, id), { entityLimit }],
    queryFn: id
      ? read(
          `/v1/devices/${encodeURIComponent(id)}?entity_limit=${entityLimit}`,
          (text) => {
            const detail = deviceDetail.parse(JSON.parse(text));
            return {
              ...detail,
              adapter_name: detail.adapter_name ?? detail.name,
              name_override: detail.name_override ?? null,
            };
          }
        )
      : skipToken,
  });
};

export const entityDetailOptions = (version: number, id: string) =>
  queryOptions({
    queryKey: ["core", version, "entities", "detail", id, "raw-and-decoded"],
    queryFn: read(`/v1/entities/${encodeURIComponent(id)}`, (text) => {
      const raw = entityDetailSchema.parse(JSON.parse(text));
      return { raw, entity: decodeEntityDetail(raw) };
    }),
  });

const historyOptions = <T>(
  version: number,
  id: string,
  kind: string,
  decode: (text: string) => Collection<T>,
  cursor?: string,
  nonce = 0,
  disposition: string | null = null
) => {
  const input = { ...page(cursor), nonce, disposition };
  const filter = disposition
    ? `&disposition=${encodeURIComponent(disposition)}`
    : "";
  return queryOptions({
    queryKey: ["core", version, "entities", kind, id, input],
    queryFn: read(
      `/v1/entities/${encodeURIComponent(id)}/${kind}?${pageSearch(input)}${filter}`,
      decode
    ),
  });
};

export const commandOptions = (version: number, id: string, cursor?: string) =>
  historyOptions(version, id, "commands", decodeCommands, cursor);

export const availabilityOptions = (
  version: number,
  id: string,
  cursor?: string
) =>
  historyOptions(
    version,
    id,
    "availability/history",
    decodeAvailability,
    cursor
  );

export const eventOptions = (
  version: number,
  id: string,
  nonce: number,
  cursor?: string
) => historyOptions(version, id, "events", decodeEvents, cursor, nonce);

export const stateOptions = (
  version: number,
  id: string,
  nonce: number,
  disposition: string,
  cursor?: string
) =>
  historyOptions(
    version,
    id,
    "state/history",
    decodeStates,
    cursor,
    nonce,
    disposition
  );

export const reconcileDevice = async (
  client: QueryClient,
  version: number,
  id: string,
  metadata: Naming
) => {
  const { queryKey } = deviceDetailOptions(version, id);
  await client.cancelQueries({ queryKey });
  client.setQueryData(queryKey, (current) =>
    current ? { ...current, ...metadata } : current
  );
  await Promise.all([
    client.invalidateQueries({ queryKey }),
    refreshAfterEdit(client, ["core", version, "devices", "list"]),
  ]);
};

export const reconcileEntity = async (
  client: QueryClient,
  version: number,
  id: string,
  deviceId: string,
  changes: { enabled: boolean } | Naming
) => {
  const { queryKey } = entityDetailOptions(version, id);
  await client.cancelQueries({ queryKey });
  client.setQueryData(queryKey, (current) => {
    if (!current) {
      return current;
    }
    const raw = { ...current.raw, ...changes };
    return { raw, entity: decodeEntityDetail(raw) };
  });
  await Promise.all([
    client.invalidateQueries({ queryKey }),
    refreshAfterEdit(client, ["core", version, "entities", "list"]),
    refreshAfterEdit(client, deviceKey(version, deviceId)),
  ]);
};
