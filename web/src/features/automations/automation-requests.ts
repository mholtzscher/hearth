import { useEffect, useState } from "react";

import {
  automationFetch,
  serializeAutomationEnablement,
} from "../../api/automation-json";
import { ApiError } from "../../api/client";
import { usePolling } from "../../api/hooks";
import { fetchAllCollectionPages } from "../../api/pagination";
import { problemCode } from "../../api/problem";
import type {
  Automation,
  AutomationDefinition,
  AutomationHistoryEntry,
  AutomationHistorySummary,
  AutomationRun,
  Collection,
  Device,
  Entity,
} from "../../api/types";
import { entityLabelText } from "./automation-read";
import { automationEntityIds } from "./definition-tree";

/**
 * The requests an Automation's pages share: its history pages and entries,
 * labels for the Entities they mention, a manual Run, and enablement. Pages own
 * when to call them; components only present what they return.
 */

export const HISTORY_PAGE_LIMIT = 50;

/** One page path for the newest-first Automation history keyset. */
export const automationHistoryPath = (
  automationId: string,
  cursor: string | undefined,
  limit = HISTORY_PAGE_LIMIT
): string =>
  `/v1/automations/${automationId}/history?limit=${limit}${
    cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""
  }`;

/**
 * One page of history summaries; `nonce` restarts it from Core. A polling
 * interval rereads it while something on it can still change.
 */
export const useAutomationHistoryPage = ({
  automationId,
  cursor,
  nonce,
  intervalMs = null,
}: {
  automationId: string;
  cursor: string | undefined;
  nonce: number;
  intervalMs?: number | null;
}) =>
  usePolling(
    `automation-history-${automationId}-${nonce}-${cursor ?? "first"}`,
    () =>
      automationFetch<Collection<AutomationHistorySummary>>(
        automationHistoryPath(automationId, cursor)
      ),
    intervalMs
  );

/** One retained Run or Skip in full, or null when none is selected; polled while it runs. */
export const useAutomationHistoryEntry = (
  automationId: string,
  entryId: string | undefined,
  intervalMs: number | null = null
) =>
  usePolling<AutomationHistoryEntry | null>(
    `automation-history-entry-${automationId}-${entryId ?? "none"}`,
    () =>
      entryId
        ? automationFetch<AutomationHistoryEntry>(
            `/v1/automations/${automationId}/history/${entryId}`
          )
        : Promise.resolve(null),
    intervalMs
  );

const EMPTY_LABELS: ReadonlyMap<string, string> = new Map();

/** Best-effort Entity labels, "Name (Device)", for the referenced IDs. The
    lookup reads the Entities and Devices collections once per server and keeps
    only the referenced IDs. A failed Entities read leaves references labeled by
    ID; a failed Devices read leaves the name alone. Neither blocks the page.
    `entityIds` is joined for effect identity, so a re-render with the same IDs
    does not refetch. */
export const useEntityLabels = (
  entityIds: string[]
): ReadonlyMap<string, string> => {
  const [labels, setLabels] = useState<ReadonlyMap<string, string>>(new Map());
  const wanted = entityIds.join(",");
  useEffect(() => {
    const ids = new Set(wanted ? wanted.split(",") : []);
    if (ids.size === 0) {
      return;
    }
    let cancelled = false;
    const devices = fetchAllCollectionPages<Device>("/v1/devices")
      .then(
        (collection) =>
          new Map(collection.items.map((device) => [device.id, device.name]))
      )
      .catch(() => new Map<string, string>());
    const load = async () => {
      try {
        const [collection, deviceNames] = await Promise.all([
          fetchAllCollectionPages<Entity>("/v1/entities"),
          devices,
        ]);
        if (cancelled) {
          return;
        }
        const found = new Map<string, string>();
        for (const entity of collection.items) {
          if (ids.has(entity.id)) {
            found.set(
              entity.id,
              entityLabelText(entity.name, deviceNames.get(entity.device_id))
            );
          }
        }
        setLabels(found);
      } catch {
        if (!cancelled) {
          setLabels(new Map());
        }
      }
    };
    void load();
    return () => {
      cancelled = true;
    };
  }, [wanted]);
  return wanted ? labels : EMPTY_LABELS;
};

/** Every Entity a definition, a retained entry or a started Run mentions. */
export const automationReferenceIds = (
  definition: AutomationDefinition | undefined,
  entry: AutomationHistoryEntry | null,
  startedRun: AutomationRun | null,
  summaries: readonly AutomationHistorySummary[] = []
): string[] => {
  const ids = new Set<string>();
  for (const snapshot of [
    definition,
    entry?.kind === "run" ? entry.run.snapshot : undefined,
    startedRun?.snapshot,
  ]) {
    if (snapshot) {
      for (const id of automationEntityIds(snapshot)) {
        ids.add(id);
      }
    }
  }
  for (const trigger of entry?.kind === "skip"
    ? entry.skip.matched_triggers
    : []) {
    if (trigger.kind !== "cron") {
      ids.add(trigger.entity_id);
    }
  }
  for (const cause of [
    entry?.kind === "run" ? entry.run.cause : entry?.skip.cause,
    startedRun?.cause,
    ...summaries.map((summary) => summary.cause),
  ]) {
    if (cause?.kind === "device_fact") {
      ids.add(cause.fact.entity_id);
    }
  }
  return [...ids];
};

/** Why a manual Run POST created no Run, when Core said so. */
export type ManualRunProblem =
  | "busy"
  | "admission_unavailable"
  | "not_found"
  | "conditions_false"
  | "conditions_unknown"
  | "conditions_blocked";

/** The known reason a manual Run POST failed, or undefined when it may have started. */
export const manualRunProblem = (
  error: unknown
): ManualRunProblem | undefined => {
  switch (problemCode(error)) {
    case "automation_busy": {
      return "busy";
    }
    case "admission_unavailable": {
      return "admission_unavailable";
    }
    case "not_found": {
      return "not_found";
    }
    case "conditions_false":
    case "conditions_unknown":
    case "conditions_blocked": {
      return problemCode(error) as ManualRunProblem;
    }
    default: {
      return undefined;
    }
  }
};

/** The Skip a blocked manual Run recorded, when Core named it. */
export const blockedSkipId = (error: unknown): string | undefined => {
  if (!(error instanceof ApiError) || typeof error.detail !== "object") {
    return undefined;
  }
  const { history_id: id } = error.detail as { history_id?: unknown };
  return typeof id === "string" && id ? id : undefined;
};

/**
 * Starts exactly one manual Run. Each accepted POST creates a distinct Run and
 * the endpoint has no idempotency key, so callers never retry an ambiguous
 * failure.
 */
export const startManualRun = (automationId: string): Promise<AutomationRun> =>
  automationFetch<AutomationRun>(`/v1/automations/${automationId}/runs`, {
    method: "POST",
  });

/**
 * Turns automatic Runs on or off by replacing the definition at its current
 * revision; a stale revision fails with `revision_conflict`.
 */
export const replaceEnablement = (
  automation: Automation,
  enabled: boolean
): Promise<Automation> =>
  automationFetch<Automation>(`/v1/automations/${automation.id}`, {
    method: "PUT",
    body: serializeAutomationEnablement(automation, enabled),
  });
