import { http, HttpResponse } from "msw";

import type {
  Automation,
  AutomationHistoryEntry,
  AutomationHistorySummary,
  AutomationRun,
} from "../src/api/types";
import {
  goodnightDocument,
  hallwayDocument,
  porchDocument,
} from "./automation-graph-fixtures";
import {
  goodnightEntries,
  goodnightWeek,
  hallwayWeek,
  porchNights,
  summaryOf,
} from "./automation-history-fixtures";
import {
  hallwayFailed,
  hallwayManual,
  hallwayRunning,
  hallwaySkipped,
  hallwaySucceeded,
  porchDark,
  porchLight,
} from "./automation-run-fixtures";

/**
 * The household Automation pages' Core: the Hallway, Porch and Goodnight
 * Automations with their retained history, a manual Run, enablement and
 * deletion. State lives in one handler set, so a story sees its own changes.
 */

const entryId = (entry: AutomationHistoryEntry) =>
  entry.kind === "run" ? entry.run.id : entry.skip.id;

export const hallwayAutomationId = hallwayWeek[0]?.automation_id ?? "";
export const porchAutomationId = porchNights[0]?.automation_id ?? "";
export const goodnightAutomationId = goodnightWeek[0]?.automation_id ?? "";

const automationOf = (
  id: string,
  revision: number,
  definition: Automation["definition"]
): Automation => ({
  id,
  revision,
  created_at: "2026-10-01T12:00:00Z",
  updated_at: "2026-11-01T12:00:00Z",
  definition,
});

const hallwayEntries = [
  hallwayRunning,
  hallwaySucceeded,
  hallwayManual,
  hallwaySkipped,
  hallwayFailed,
];

const notFound = () =>
  HttpResponse.json(
    { title: "Not Found", status: 404, code: "not_found" },
    { status: 404 }
  );

export interface HouseholdScenario {
  /** History for each Automation id; omitted ids use the fixture weeks. */
  history?: Record<string, AutomationHistorySummary[]>;
  /** Automations the list endpoint returns; omitted uses all three. */
  automations?: string[];
}

export const householdAutomationHandlers = (
  scenario: HouseholdScenario = {}
) => {
  const automations = new Map<string, Automation>(
    [
      automationOf(hallwayAutomationId, 3, hallwayDocument.definition),
      automationOf(porchAutomationId, 1, porchDocument.definition),
      automationOf(goodnightAutomationId, 1, goodnightDocument.definition),
    ]
      .filter(
        (automation) =>
          !scenario.automations || scenario.automations.includes(automation.id)
      )
      .map((automation) => [automation.id, automation])
  );
  const history = new Map<string, AutomationHistorySummary[]>([
    [hallwayAutomationId, [...hallwayWeek]],
    [porchAutomationId, [...porchNights]],
    [goodnightAutomationId, [...goodnightWeek]],
    ...Object.entries(scenario.history ?? {}),
  ]);
  const entries = new Map<string, AutomationHistoryEntry>(
    [...hallwayEntries, porchDark, porchLight, ...goodnightEntries].map(
      (entry) => [entryId(entry), entry]
    )
  );
  let started = 0;
  let created = 0;
  return [
    http.get("/v1/automations", () =>
      // Core omits next_cursor on the last page.
      HttpResponse.json({ items: [...automations.values()] })
    ),
    http.get("/v1/automations/:id", ({ params }) => {
      const found = automations.get(String(params.id));
      return found ? HttpResponse.json(found) : notFound();
    }),
    http.get("/v1/automations/:id/history", ({ params, request }) => {
      const items = history.get(String(params.id)) ?? [];
      const url = new URL(request.url);
      const limit = Number(url.searchParams.get("limit") ?? 50);
      const from = Number(url.searchParams.get("cursor") ?? 0);
      const page = items.slice(from, from + limit);
      const next = from + limit < items.length ? String(from + limit) : "";
      return HttpResponse.json({
        items: page,
        ...(next ? { next_cursor: next } : {}),
      });
    }),
    http.get("/v1/automations/:id/history/:entryId", ({ params }) => {
      const found = entries.get(String(params.entryId));
      return found ? HttpResponse.json(found) : notFound();
    }),
    http.post("/v1/automations/:id/runs", ({ params }) => {
      const id = String(params.id);
      const automation = automations.get(id);
      if (!automation || hallwayRunning.kind !== "run") {
        return notFound();
      }
      started += 1;
      // A fresh Run of this Automation, still in its first Step.
      const run: AutomationRun = {
        ...hallwayRunning.run,
        id: `arn_01950000-0000-7000-8000-${String(started).padStart(12, "0")}`,
        automation_id: id,
        automation_name: automation.definition.name,
        revision: automation.revision,
        snapshot: automation.definition,
        cause: { kind: "manual" },
        started_at: new Date().toISOString(),
        executions: [],
        status: "running",
      };
      const entry: AutomationHistoryEntry = { kind: "run", run };
      entries.set(run.id, entry);
      history.set(id, [summaryOf(entry), ...(history.get(id) ?? [])]);
      return HttpResponse.json(run, { status: 202 });
    }),
    http.put("/v1/automations/:id", async ({ params, request }) => {
      const current = automations.get(String(params.id));
      if (!current) {
        return notFound();
      }
      const body = (await request.json()) as {
        definition: Automation["definition"];
      };
      const next = {
        ...current,
        revision: current.revision + 1,
        definition: body.definition,
      };
      automations.set(current.id, next);
      return HttpResponse.json(next);
    }),
    http.post("/v1/automations", async ({ request }) => {
      // Save as new: a fresh Automation with the posted definition.
      const definition = (await request.json()) as Automation["definition"];
      created += 1;
      const automation: Automation = {
        id: `aut_01950000-0000-7000-8000-${String(created).padStart(12, "0")}`,
        revision: 1,
        created_at: new Date().toISOString(),
        updated_at: new Date().toISOString(),
        definition,
      };
      automations.set(automation.id, automation);
      history.set(automation.id, []);
      return HttpResponse.json(automation, { status: 201 });
    }),
    http.delete("/v1/automations/:id", ({ params }) => {
      automations.delete(String(params.id));
      return new HttpResponse(null, { status: 204 });
    }),
  ];
};
