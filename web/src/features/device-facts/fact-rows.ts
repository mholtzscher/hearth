import type { DeviceFact } from "../../api/device-facts.ts";

export interface FactRow {
  fact: DeviceFact;
  id: string;
  segment: number;
}

export interface EntityEnrichment {
  name: string;
  type: string;
  deviceId: string;
  deviceName: string;
  unit?: string;
}
