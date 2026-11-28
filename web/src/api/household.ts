import { apiFetch } from "./client.ts";

/** Household-wide settings fixed by Core configuration (`GET /v1/household`). */
export interface HouseholdSettings {
  /** IANA time zone name, such as "America/New_York". */
  timezone: string;
  unit_system: "metric" | "us";
}

export const fetchHouseholdSettings = (): Promise<HouseholdSettings> =>
  apiFetch<HouseholdSettings>("/v1/household");
