import { z } from "zod";

import { apiFetch } from "./client.ts";
import { coreRead } from "./core-read.ts";

const destination = z.object({
  id: z.string(),
  name: z.string(),
  available: z.boolean(),
});

const attempt = z.object({
  id: z.string(),
  destination_id: z.string(),
  destination_name: z.string(),
  title: z.string(),
  message: z.string(),
  status: z.enum(["running", "accepted", "rejected", "not_sent", "unknown"]),
  started_at: z.string(),
  deadline: z.string(),
  completed_at: z.string().nullable(),
  reason_code: z.string().optional(),
  receipt: z.string().optional(),
});

export type NotificationDestination = z.infer<typeof destination>;
export type NotificationAttempt = z.infer<typeof attempt>;

export interface NotificationPage<T> {
  items: T[];
  next_cursor: string | null;
}

const destinations = z.object({
  items: z.array(destination),
  next_cursor: z.string().nullable(),
});
const attempts = z.object({
  items: z.array(attempt),
  next_cursor: z.string().nullable(),
});

const readNotification = <T>(path: string, schema: z.ZodType<T>) =>
  coreRead((signal) =>
    apiFetch(path, { signal }, (text) => schema.parse(JSON.parse(text)))
  );

export const notificationsApi = {
  destinations: ({ cursor, limit }: { cursor: string | null; limit: 50 }) =>
    readNotification(
      `/v1/notification-destinations?limit=${limit}${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""}`,
      destinations
    ),
  destination: (id: string) =>
    readNotification(
      `/v1/notification-destinations/${encodeURIComponent(id)}`,
      destination
    ),
  // Intentionally one fetch: a repeat invocation can produce another message.
  send: (id: string, title: string, message: string) =>
    apiFetch<NotificationAttempt>(
      `/v1/notification-destinations/${encodeURIComponent(id)}/notifications`,
      { method: "POST", body: JSON.stringify({ title, message }) }
    ),
  attempts: ({
    destinationId,
    cursor,
    limit,
  }: {
    destinationId: string | null;
    cursor: string | null;
    limit: 50;
  }) =>
    readNotification(
      `/v1/notifications?limit=${limit}${destinationId ? `&destination_id=${encodeURIComponent(destinationId)}` : ""}${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""}`,
      attempts
    ),
  attempt: (id: string) =>
    readNotification(`/v1/notifications/${encodeURIComponent(id)}`, attempt),
};
