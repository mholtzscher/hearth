import { z } from "zod";

import { getBaseUrl } from "./client";

export const DEVICE_FACT_STREAM = "/v1/debug/device-facts/stream";
export const DEVICE_FACT_GAPS = ["connected", "overflow"] as const;

const id = (prefix: string) =>
  z
    .string()
    .regex(
      new RegExp(
        `^${prefix}_[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`,
        "u"
      )
    );

// Entity support metadata is unavailable here. Forecast arrays are nested.
const state = z.union([
  z.null(),
  z.boolean(),
  z.number(),
  z.string(),
  z.record(z.string(), z.json()),
]);

const envelope = {
  entity_id: id("ent"),
  received_at: z.iso.datetime({ offset: true }),
  sequence: z.int().positive(),
};

const factSchema = z.union([
  z.strictObject({
    ...envelope,
    body: z.strictObject({
      disposition: z.enum(["applied", "unchanged"]),
      kind: z.literal("reading"),
      previous_value: state.optional(),
      value: state,
    }),
    report_id: id("obs"),
  }),
  z.strictObject({
    ...envelope,
    body: z.strictObject({
      kind: z.literal("event"),
      name: z.string().regex(/^[a-z0-9][a-z0-9_-]{0,62}$/u),
    }),
    report_id: id("evt"),
  }),
]);

const gapSchema = z.strictObject({ reason: z.enum(DEVICE_FACT_GAPS) });

export type DeviceFact = z.infer<typeof factSchema>;
export type DeviceFactEvent =
  | { type: "fact"; fact: DeviceFact }
  | { type: "gap"; reason: z.infer<typeof gapSchema>["reason"] }
  | { type: "open" | "reconnecting" | "closed" | "invalid" };

const decode = (event: MessageEvent<string>): DeviceFactEvent => {
  try {
    const data: unknown = JSON.parse(event.data);
    if (event.type === "gap") {
      return { type: "gap", ...gapSchema.parse(data) };
    }
    return { type: "fact", fact: factSchema.parse(data) };
  } catch {
    return { type: "invalid" };
  }
};

export const openDeviceFacts = (emit: (event: DeviceFactEvent) => void) => {
  const source = new EventSource(`${getBaseUrl()}${DEVICE_FACT_STREAM}`);
  const frame = (event: MessageEvent<string>) => emit(decode(event));
  const open = () => emit({ type: "open" });
  const error = () =>
    emit({
      type:
        source.readyState === EventSource.CLOSED ? "closed" : "reconnecting",
    });

  source.addEventListener("fact", frame);
  source.addEventListener("gap", frame);
  source.addEventListener("open", open);
  source.addEventListener("error", error);
  return () => {
    source.removeEventListener("fact", frame);
    source.removeEventListener("gap", frame);
    source.removeEventListener("open", open);
    source.removeEventListener("error", error);
    source.close();
  };
};
