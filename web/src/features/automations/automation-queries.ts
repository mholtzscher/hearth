import { queryOptions } from "@tanstack/react-query";
import type { QueryClient } from "@tanstack/react-query";
import { z } from "zod";

import { dateTimeConditionSchema } from "../../api/automation-date-time";
import { getAutomation } from "../../api/automations";
import { ReadFailure } from "../../api/client";
import { readCollection } from "../../api/collection-queries";
import { coreRead } from "../../api/core-read";
import { refreshAfterEdit } from "../../api/query-client";
import type { Automation } from "../../api/types";

// Retained snapshots can have empty arms that new authoring documents forbid.
// Check the tree structure without applying write rules.
const node = z.object({ id: z.string() });
const condition: z.ZodType = z.lazy(() =>
  z.discriminatedUnion("kind", [
    dateTimeConditionSchema,
    node.extend({ kind: z.literal("not"), child: condition }),
    node.extend({ kind: z.enum(["all", "any"]), children: z.array(condition) }),
    node.extend({ kind: z.literal("entity_state"), entity_id: z.string() }),
    node.extend({ kind: z.literal("expression"), expr: z.string() }),
    node.extend({
      kind: z.literal("trigger"),
      trigger_ids: z.array(z.string()),
    }),
  ])
);
const stepSequence = (leafKind: z.ZodType) => {
  const steps: z.ZodType = z.lazy(() =>
    z.array(
      z.union([
        node
          .extend({
            kind: z.literal("if"),
            conditions: condition,
            else: steps.optional(),
          })
          .loose()
          .refine((step) => steps.safeParse(step.then).success),
        node.extend({
          kind: z.literal("choose"),
          branches: z.array(node.extend({ conditions: condition, steps })),
          default: steps.optional(),
        }),
        node.extend({ kind: leafKind }),
      ])
    )
  );
  return steps;
};

const knownSteps = stepSequence(
  z.enum([
    "command",
    "delay",
    "function",
    "notification",
    "read_state",
    "set_variables",
    "sub_automation",
  ])
);

const seconds = z.int().min(1).max(2_592_000);
const comparisons = z.array(
  z.object({ value_pointer: z.string(), operator: z.string() })
);
export const sequenceTriggerSchema = z
  .object({
    id: z.string(),
    kind: z.literal("sequence"),
    stages: z
      .array(
        z.strictObject({
          entity_id: z.string(),
          comparisons: comparisons.min(1).max(8),
          for_seconds: seconds,
        })
      )
      .min(1)
      .max(8),
    within_seconds: seconds.optional(),
  })
  .refine(
    (trigger) =>
      trigger.stages.length > 1 || trigger.within_seconds === undefined
  );

const trigger = z.union([
  sequenceTriggerSchema,
  z.object({ kind: z.enum(["observation", "entity_event", "cron"]) }),
]);

export const automationRowSchema = z.object({
  id: z.string(),
  revision: z.number(),
  updated_at: z.string(),
  definition: z.object({
    name: z.string(),
    enabled: z.boolean(),
    triggers: z.array(trigger),
    conditions: condition.optional(),
    steps: knownSteps,
  }),
});

export const automationDetailSchema = automationRowSchema.extend({
  created_at: z.string(),
  sequence_statuses: z
    .array(
      z.object({
        trigger_id: z.string(),
        stage: z.int().min(1).max(8),
        rearming: z.boolean().optional(),
        due_at: z.iso.datetime().optional(),
        deadline: z.iso.datetime().optional(),
      })
    )
    .optional(),
});

// The household drawing can explain an unsupported Step. Still validate every
// known arm, even when it contains a Step introduced by a newer Core.
const detailReadSchema = automationDetailSchema.extend({
  definition: automationRowSchema.shape.definition.extend({
    steps: stepSequence(
      z
        .string()
        .min(1)
        .refine((kind) => kind !== "if" && kind !== "choose")
    ),
  }),
});

export const automationDetailOptions = (version: number, id: string) =>
  queryOptions({
    queryKey: ["core", version, "automations", "detail", id] as const,
    queryFn: coreRead(async (signal) => {
      const automation = await getAutomation(id, signal);
      const result = detailReadSchema.safeParse(automation);
      if (!result.success) {
        throw new ReadFailure(
          "invalid-response",
          "Hearth returned an invalid Automation detail.",
          result.error
        );
      }
      return automation;
    }),
    // Exact JSON is keyed by object identity, even when numbers round alike.
    structuralSharing: false,
  });

export const automationListKey = (version: number) =>
  ["core", version, "automations", "list"] as const;

// Canvas labels need only names, even for Steps from a newer Core.
// The library checks the complete rows in its own observer.
const automationName = z.object({
  id: z.string(),
  definition: z.object({ name: z.string() }),
});
export const allAutomationsOptions = (version: number) =>
  queryOptions({
    queryKey: [...automationListKey(version), "all"] as const,
    queryFn: readCollection<z.infer<typeof automationName>>(
      "/v1/automations",
      z.array(automationName)
    ),
    structuralSharing: false,
  });

export const automationHistoryKey = (version: number, id: string) =>
  ["core", version, "automations", "history", id] as const;

export const reconcileAutomation = async (
  client: QueryClient,
  version: number,
  automation: Automation
) => {
  const { queryKey } = automationDetailOptions(version, automation.id);
  await client.cancelQueries({ queryKey });
  client.setQueryData(queryKey, automation);
  void refreshAfterEdit(client, automationListKey(version));
};

export const reconcileAutomationRemoval = async (
  client: QueryClient,
  version: number,
  id: string
) => {
  const queryKey = automationListKey(version);
  await client.cancelQueries({ queryKey });
  // The library renders the canvas's cached rows while it refreshes.
  client.setQueryData(
    allAutomationsOptions(version).queryKey,
    (list) =>
      list && { ...list, items: list.items.filter((row) => row.id !== id) }
  );
  void client.invalidateQueries({ queryKey });
};

export const invalidateAutomationHistory = async (
  client: QueryClient,
  version: number,
  id: string
) => {
  const history = automationHistoryKey(version, id);
  // Starting a Run changes summaries, not the previously selected entry.
  await Promise.all([
    refreshAfterEdit(client, [...history, "summaries"]),
    refreshAfterEdit(client, [...history, "latest"]),
  ]);
};
