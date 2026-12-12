import { z } from "zod";

import { apiFetch } from "./client.ts";

/** Household-wide settings fixed by Core configuration (`GET /v1/household`). */
export interface HouseholdSettings {
  /** IANA time zone name, such as "America/New_York". */
  timezone: string;
  unit_system: "metric" | "us";
}

const settings = z.object({
  timezone: z.string().min(1),
  unit_system: z.enum(["metric", "us"]),
});

const decodeSettings = (text: string): HouseholdSettings => {
  const result = settings.parse(JSON.parse(text));
  // Reject unknown zones here rather than throwing when formatting Run times.
  Intl.DateTimeFormat(undefined, { timeZone: result.timezone });
  return result;
};

export const fetchHouseholdSettings = (signal?: AbortSignal) =>
  apiFetch("/v1/household", { signal }, decodeSettings);
