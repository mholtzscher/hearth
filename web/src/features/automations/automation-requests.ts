import { useQuery } from "@tanstack/react-query";
import { useCallback } from "react";
import { z } from "zod";

import { dateTimeEvidenceSchema } from "../../api/automation-date-time";
import {
  automationFetch,
  jsonSourceAt,
  serializeAutomationEnablement,
} from "../../api/automation-json";
import { ApiError, ReadFailure, useBaseUrlVersion } from "../../api/client";
import {
  allDevicesOptions,
  allEntitiesOptions,
} from "../../api/collection-queries";
import { coreRead } from "../../api/core-read";
import { problemCode } from "../../api/problem";
import type {
  ActivityFilter,
  ActivityPage,
  Automation,
  AutomationDefinition,
  AutomationHistoryEntry,
  AutomationHistorySummary,
  AutomationRun,
  Collection,
} from "../../api/types";
import {
  automationDetailSchema,
  automationHistoryKey,
  automationRowSchema,
  sequenceTriggerSchema,
} from "./automation-queries";
import { entityLabelText } from "./automation-read";
import { automationEntityIds, triggerEntityIds } from "./definition-tree";
import { checkAutomationWriteSize } from "./document";

/**
 * The requests an Automation's pages share: its history pages and entries,
 * labels for the Entities they mention, a manual Run, and enablement. Pages own
 * when to call them; components only present what they return.
 */

export const HISTORY_PAGE_LIMIT = 50;

/** One page path for the newest-first Automation history keyset. */
const automationHistoryPath = (
  automationId: string,
  cursor: string | undefined,
  limit: number,
  filter?: ActivityFilter
): string =>
  `/v1/automations/${automationId}/history?limit=${limit}${
    cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""
  }${filter ? `&filter=${filter}` : ""}`;

const listSchema = z.object({
  items: z.array(automationRowSchema),
  next_cursor: z.string().nullish(),
});

const runStatus = z.enum(["running", "succeeded", "failed", "interrupted"]);
const skipReason = z.enum([
  "automation_busy",
  "stale_fact",
  "conditions_false",
  "conditions_unknown",
]);
const sequenceCause = z.object({
  kind: z.literal("sequence"),
  evidence: z
    .object({
      trigger_id: z.string(),
      stages: z
        .array(
          z.object({
            started_at: z.iso.datetime(),
            due_at: z.iso.datetime(),
            confirmed_at: z.iso.datetime(),
          })
        )
        .min(1)
        .max(8),
      deadline: z.iso.datetime().optional(),
    })
    .refine(
      (evidence) =>
        evidence.stages.length > 1 || evidence.deadline === undefined
    ),
});
const sharedCauses = [
  z.object({ kind: z.enum(["manual", "schedule"]) }),
  z.object({
    kind: z.literal("invocation"),
    parent_automation_id: z.string(),
    parent_run_id: z.string(),
    parent_step_id: z.string(),
  }),
  z.object({
    kind: z.literal("device_fact"),
    fact: z.object({
      family: z.enum(["observation", "entity_event"]),
      entity_id: z.string(),
      fact_id: z.string(),
      emitted_at: z.string(),
      observation_id: z.string().optional(),
      disposition: z.string().optional(),
      event_id: z.string().optional(),
      name: z.string().optional(),
    }),
  }),
] as const;
const summarySchema = z.object({
  id: z.string(),
  recorded_at: z.string(),
  cause: z.discriminatedUnion("kind", [
    ...sharedCauses,
    z.strictObject({ kind: z.literal("sequence") }),
  ]),
});
const historySchema = z.object({
  items: z.array(
    z.discriminatedUnion("kind", [
      summarySchema.extend({
        kind: z.literal("run"),
        status: z.string(),
        started_at: z.iso.datetime({ offset: true }).optional(),
        completed_at: z.iso.datetime({ offset: true }).optional(),
        context: z
          .enum([
            "command_failed",
            "waiting",
            "core_stopping",
            "core_restarted",
            "executor_fault",
          ])
          .optional(),
      }),
      summarySchema.extend({
        kind: z.literal("skip"),
        reason: z.string(),
        started_at: z.never().optional(),
        completed_at: z.never().optional(),
        context: z.never().optional(),
      }),
    ])
  ),
  next_cursor: z.string().nullish(),
  counts: z
    .record(
      z.enum(["all", "problems", "completed", "skipped", "running"]),
      z.int().nonnegative()
    )
    .optional(),
});
const firstActivityPageSchema = historySchema.required({ counts: true });

const comparisons = z.array(
  z.object({ value_pointer: z.string(), operator: z.string() })
);
const entityTrigger = z.object({ id: z.string(), entity_id: z.string() });
const triggers = z.array(
  z.discriminatedUnion("kind", [
    z.object({
      id: z.string(),
      kind: z.literal("cron"),
      expression: z.string(),
    }),
    entityTrigger.extend({
      kind: z.literal("entity_event"),
      event_name: z.string(),
    }),
    sequenceTriggerSchema,
    entityTrigger.extend({
      kind: z.literal("observation"),
      dispositions: z.array(z.string()),
      comparisons: comparisons.optional(),
      previous_comparisons: comparisons.optional(),
    }),
  ])
);

const node = z.object({ id: z.string(), result: z.string() });
const evaluation = z.object({
  result: z.string(),
  nodes: z.array(
    z.discriminatedUnion("kind", [
      dateTimeEvidenceSchema,
      node.extend({ kind: z.literal("expression"), value: z.boolean() }),
      node.extend({
        kind: z.literal("trigger"),
        matched_trigger_ids: z.array(z.string()),
      }),
      node.extend({
        kind: z.literal("entity_state"),
        unknown_reason: z.string().optional(),
        observation_id: z.string().optional(),
        observed_at: z.string().optional(),
      }),
    ])
  ),
});

// Validate the evidence rendered by the timeline, leaving arbitrary recorded
// values and exact source spans to the Automation JSON decoder.
const valueFailure = z.object({
  failure_code: z.string(),
  field: z.string().optional(),
  condition_id: z.string().optional(),
});
const evidence = z.object({
  value_failure: valueFailure.optional(),
  reason_code: z.string().optional(),
});
const execution = z.object({
  sequence: z.number().int().nonnegative(),
  step_id: z.string(),
  phase: runStatus,
  started_at: z.string().datetime({ offset: true }),
  completed_at: z.string().optional(),
});
const executions = z.array(
  z.discriminatedUnion("kind", [
    execution.extend({
      kind: z.enum(["if", "choose"]),
      evidence: evidence.extend({
        outcome: z.string(),
        selected_branch_id: z.string().optional(),
        failure_code: z.string().optional(),
        evaluations: z.array(z.object({ evaluation })),
      }),
    }),
    execution.extend({
      kind: z.literal("command"),
      evidence: evidence.extend({
        command_id: z.string().optional(),
        verified_command_id: z.string().optional(),
        command_outcome: z.string().optional(),
        correlation_id: z.string().optional(),
      }),
    }),
    execution.extend({
      kind: z.literal("notification"),
      evidence: evidence.extend({
        attempt_id: z.string().optional(),
        outcome: z.string().optional(),
      }),
    }),
    execution.extend({
      kind: z.literal("function"),
      evidence: evidence.extend({
        invocation_id: z.string().optional(),
        invocation_outcome: z.string().optional(),
        catalog_revision: z.string().optional(),
      }),
    }),
    execution.extend({
      kind: z.literal("sub_automation"),
      evidence: evidence.extend({
        child_run_id: z.string().optional(),
        skip_id: z.string().optional(),
        child_status: z.string().optional(),
        child_failure_code: z.string().optional(),
      }),
    }),
    execution.extend({
      kind: z.enum(["delay", "read_state", "set_variables"]),
      evidence,
    }),
  ])
);

const retained = z.object({
  id: z.string(),
  automation_name: z.string(),
  revision: z.number(),
  cause: z.discriminatedUnion("kind", [...sharedCauses, sequenceCause]),
  condition_decision: z.discriminatedUnion("mode", [
    z.object({ mode: z.enum(["not_configured", "not_evaluated", "bypassed"]) }),
    z.object({ mode: z.literal("evaluated"), evaluation }),
  ]),
});
const runFields = retained.extend({
  id: z.string().min(1),
  automation_id: z.string(),
  started_at: z.string(),
  matched_trigger_ids: z.array(z.string()),
  snapshot: automationRowSchema.shape.definition.extend({ triggers }),
  executions,
});
const runSchema = z.discriminatedUnion("status", [
  runFields.extend({ status: z.literal("running") }),
  runFields.extend({
    status: z.literal("succeeded"),
    completed_at: z.string(),
  }),
  runFields.extend({
    status: z.enum(["failed", "interrupted"]),
    completed_at: z.string(),
    failure_code: z.string(),
  }),
]);
const entrySchema = z.discriminatedUnion("kind", [
  z.object({ kind: z.literal("run"), run: runSchema }),
  z.object({
    kind: z.literal("skip"),
    skip: retained.extend({
      reason: skipReason,
      matched_triggers: triggers,
    }),
  }),
]);

// Check the envelope without replacing objects carrying exact JSON source.
const checked = <T>(value: T, schema: z.ZodType, resource: string): T => {
  const result = schema.safeParse(value);
  if (!result.success) {
    throw new ReadFailure(
      "invalid-response",
      `Hearth returned an invalid ${resource}.`,
      result.error
    );
  }
  return value;
};

export const checkedAutomationList = (page: Collection<unknown>) =>
  checked(page, listSchema, "Automation list") as Collection<Automation>;

export const fetchAutomationHistoryPage = async (
  automationId: string,
  cursor: string | undefined,
  limit: number,
  signal?: AbortSignal,
  filter?: ActivityFilter
) =>
  checked(
    await automationFetch<ActivityPage>(
      automationHistoryPath(automationId, cursor, limit, filter),
      signal ? { signal } : undefined
    ),
    filter && !cursor ? firstActivityPageSchema : historySchema,
    "Automation history page"
  );

/** The detail view reads a single page at its current cursor. */
export const useAutomationHistoryPage = ({
  automationId,
  cursor,
  nonce,
}: {
  automationId: string;
  cursor: string | undefined;
  nonce: number;
}) => {
  const version = useBaseUrlVersion();
  const { data, error, isFetching, refetch } = useQuery({
    queryKey: [
      ...automationHistoryKey(version, automationId),
      "summaries",
      { cursor: cursor ?? null, limit: HISTORY_PAGE_LIMIT, nonce },
    ],
    queryFn: coreRead((signal) =>
      fetchAutomationHistoryPage(
        automationId,
        cursor,
        HISTORY_PAGE_LIMIT,
        signal
      )
    ),
    structuralSharing: false,
  });
  const refresh = useCallback(async () => {
    await refetch();
  }, [refetch]);
  return {
    data: data ?? null,
    error: isFetching ? null : error,
    loading: isFetching,
    refresh,
  };
};

/** One retained Run or Skip in full, or null when none is selected; polled while it runs. */
export const useAutomationHistoryEntry = (
  automationId: string,
  entryId: string | undefined,
  intervalMs: number | null = null
) => {
  const version = useBaseUrlVersion();
  const { data, error, isFetching, refetch } = useQuery({
    queryKey: [
      ...automationHistoryKey(version, automationId),
      "detail",
      entryId ?? null,
    ],
    enabled: Boolean(entryId),
    queryFn: coreRead(async (signal) => {
      if (!entryId) {
        return null;
      }
      return checked(
        await automationFetch<AutomationHistoryEntry>(
          `/v1/automations/${automationId}/history/${entryId}`,
          { signal }
        ),
        entrySchema,
        "Automation history entry"
      );
    }),
    refetchInterval: intervalMs ?? false,
    structuralSharing: false,
  });
  const refresh = useCallback(async () => {
    await refetch();
  }, [refetch]);
  return {
    data: data ?? null,
    error: isFetching ? null : error,
    loading: isFetching,
    refresh,
  };
};

/** Share the complete Entity collection between trigger wording and labels.
    Missing Device names leave the Entity name alone; missing Entities fall
    back to IDs. Changing references only changes the local selection. */
export const useAutomationEntityReferences = (entityIds: string[]) => {
  const version = useBaseUrlVersion();
  const enabled = entityIds.length > 0;
  const { data: entities } = useQuery({
    ...allEntitiesOptions(version),
    enabled,
  });
  const { data: devices } = useQuery({
    ...allDevicesOptions(version),
    enabled,
  });
  const wanted = new Set(entityIds);
  const deviceNames = new Map(
    devices?.items.map((device) => [device.id, device.name])
  );
  const labels = new Map<string, string>();
  for (const entity of entities?.items ?? []) {
    if (wanted.has(entity.id)) {
      labels.set(
        entity.id,
        entityLabelText(entity.name, deviceNames.get(entity.device_id))
      );
    }
  }
  return { entities, labels };
};

export const useEntityLabels = (
  entityIds: string[]
): ReadonlyMap<string, string> =>
  useAutomationEntityReferences(entityIds).labels;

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
    for (const id of triggerEntityIds(trigger)) {
      ids.add(id);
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
export const startManualRun = async (
  automationId: string
): Promise<AutomationRun> => {
  try {
    const run = await automationFetch<AutomationRun>(
      `/v1/automations/${automationId}/runs`,
      { method: "POST" }
    );
    runSchema
      .refine((result) => result.automation_id === automationId)
      .parse(run);
    return run;
  } catch (error) {
    if (error instanceof ApiError) {
      throw error;
    }
    throw new Error(
      "Hearth couldn't confirm the Run. Check history before running again.",
      { cause: error }
    );
  }
};

/**
 * Turns automatic Runs on or off by replacing the definition at its current
 * revision; a stale revision fails with `revision_conflict`.
 */
export const replaceEnablement = async (
  automation: Automation,
  enabled: boolean
): Promise<Automation> => {
  const body = serializeAutomationEnablement(automation, enabled);
  checkAutomationWriteSize(jsonSourceAt(body, ["definition"]));
  const updated = await automationFetch<Automation>(
    `/v1/automations/${automation.id}`,
    {
      method: "PUT",
      body,
    }
  );
  return checked(
    updated,
    automationDetailSchema.extend({ id: z.literal(automation.id) }),
    "Automation enablement response"
  );
};
