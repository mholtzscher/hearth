import { http, HttpResponse } from "msw";

import type {
  Automation,
  AutomationDefinition,
  AutomationHistoryEntry,
  AutomationHistorySummary,
  AutomationRun,
  AutomationTrigger,
} from "../src/api/types";
import { summaryOf } from "./automation-history-fixtures";
import { entityId } from "./fixtures";

/**
 * Synthetic detections for the household Automation page: a held-availability
 * Trigger and a held-Baseline Trigger, with the retained evidence each cause
 * records. They do not execute. The availability definition is built directly
 * rather than through `readAutomationDocument` because this build's checked-in
 * Core schema predates that kind; Core will validate it once D3 lands.
 */

export const detectionAutomationId = "aut_01920000-0000-7000-8000-000000000031";
export const detectionAutomationName = "Air quality check";
export const availabilitySkipId = "ask_01920000-0000-7000-8000-000000000032";
export const baselineRunId = "arn_01920000-0000-7000-8000-000000000033";

/** Office air sensor: an availability status with no numeric State. */
export const availabilityEntity = 716;
/** Bedroom CO2: a numeric State in ppm, for the Baseline Trigger. */
export const co2Entity = 717;

export const heldAvailabilityTrigger: AutomationTrigger = {
  id: "air-offline",
  kind: "held_availability",
  entity_id: entityId(availabilityEntity),
  statuses: ["unavailable", "unknown"],
  for_seconds: 3600,
};

export const heldBaselineTrigger: AutomationTrigger = {
  id: "co2-unusual",
  kind: "held_baseline",
  entity_id: entityId(co2Entity),
  value_pointer: "",
  direction: "above",
  deviations: 3.5,
  for_seconds: 1800,
};

const wait = {
  id: "settle",
  kind: "delay" as const,
  duration_ms: 60_000,
};

/** The saved definition read on the page: both detection Triggers. */
export const detectionDefinition: AutomationDefinition = {
  name: detectionAutomationName,
  enabled: true,
  triggers: [heldAvailabilityTrigger, heldBaselineTrigger],
  steps: [wait],
};

/** A Run's own snapshot may hold only the Baseline Trigger the run matched. */
const baselineDefinition: AutomationDefinition = {
  name: detectionAutomationName,
  enabled: true,
  triggers: [heldBaselineTrigger],
  steps: [wait],
};

export const detectionAutomation: Automation = {
  id: detectionAutomationId,
  revision: 2,
  created_at: "2026-09-01T12:00:00Z",
  updated_at: "2026-11-01T12:00:00Z",
  definition: detectionDefinition,
};

const availabilityCause = {
  kind: "held_availability" as const,
  evidence: {
    trigger_id: "air-offline",
    started_at: "2026-11-09T07:00:00Z",
    due_at: "2026-11-09T08:00:00Z",
    status: "unavailable" as const,
    reason_code: "device_unreachable",
  },
};

const baselineCause = {
  kind: "held_baseline" as const,
  evidence: {
    trigger_id: "co2-unusual",
    started_at: "2026-11-09T08:00:00Z",
    due_at: "2026-11-09T08:30:00Z",
    value: 2104,
    threshold: 1561,
    baseline: {
      hour_start: "2026-11-09T08:00:00Z",
      center: 1198,
      spread: 104,
      samples: 12,
      from: "2026-10-28T08:00:00Z",
    },
  },
};

/**
 * The air sensor's hold matched while the automation already carried newer
 * Triggers, so the Skip retains both matched definitions for the read view.
 */
export const availabilitySkip: AutomationHistoryEntry = {
  kind: "skip",
  skip: {
    id: availabilitySkipId,
    automation_id: detectionAutomationId,
    automation_name: detectionAutomationName,
    revision: 1,
    cause: availabilityCause,
    condition_decision: { mode: "not_configured", bypass_requested: false },
    matched_triggers: [heldAvailabilityTrigger, heldBaselineTrigger],
    reason: "conditions_false",
    skipped_at: "2026-11-09T08:00:00Z",
  },
};

export const baselineRun: AutomationHistoryEntry = {
  kind: "run",
  run: {
    id: baselineRunId,
    automation_id: detectionAutomationId,
    automation_name: detectionAutomationName,
    revision: 2,
    cause: baselineCause,
    matched_trigger_ids: ["co2-unusual"],
    started_at: "2026-11-09T08:30:00Z",
    snapshot: baselineDefinition,
    executions: [
      {
        step_id: "settle",
        sequence: 0,
        kind: "delay",
        phase: "succeeded",
        started_at: "2026-11-09T08:30:00Z",
        completed_at: "2026-11-09T08:31:00Z",
        evidence: {},
      },
    ],
    data_evidence: "recorded",
    value_initialization: null,
    condition_decision: { mode: "not_configured", bypass_requested: false },
    status: "succeeded",
    completed_at: "2026-11-09T08:31:00Z",
  } satisfies AutomationRun,
};

export const detectionEntries = [baselineRun, availabilitySkip] as const;

export const detectionSummaries: AutomationHistorySummary[] =
  detectionEntries.map(summaryOf);

/** Core reads for the detection page and its retained evidence. */
export const detectionHandlers = (entry: AutomationHistoryEntry) => [
  http.get(`/v1/automations/${detectionAutomationId}`, () =>
    HttpResponse.json(detectionAutomation)
  ),
  http.get(`/v1/automations/${detectionAutomationId}/history`, () =>
    HttpResponse.json({ items: [summaryOf(entry)] })
  ),
  http.get(`/v1/automations/${detectionAutomationId}/history/:entryId`, () =>
    HttpResponse.json(entry)
  ),
];
