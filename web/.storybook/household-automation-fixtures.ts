import { http, HttpResponse } from "msw";

import type {
  Automation,
  AutomationHistoryEntry,
  AutomationHistorySummary,
  AutomationRun,
} from "../src/api/types";
import {
  activityPage,
  isActivityFilter,
  plainSummary,
} from "./automation-activity-fixtures";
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
  manualAdmission,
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

const problem = (status: number, title: string, detail: string, code: string) =>
  HttpResponse.json(
    { type: "about:blank", title, status, detail, code },
    { status, headers: { "Content-Type": "application/problem+json" } }
  );

const notFound = () =>
  problem(404, "Not Found", "automation resource not found", "not_found");

const revisionConflict = () =>
  problem(409, "Conflict", "automation revision conflict", "revision_conflict");

const queryProblem = (
  url: URL,
  message: string,
  value: string | number,
  field = "expected_revision"
) =>
  HttpResponse.json(
    {
      $schema: new URL("/schemas/ErrorModel.json", url).href,
      status: 422,
      title: "Unprocessable Entity",
      detail: "validation failed",
      errors: [{ location: `query.${field}`, message, value }],
    },
    { status: 422, headers: { "Content-Type": "application/problem+json" } }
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
      const id = String(params.id);
      const items = (history.get(id) ?? []).filter(
        (item) => item.automation_id === id
      );
      const url = new URL(request.url);
      const limit = Number(url.searchParams.get("limit") ?? 50);
      const filter = url.searchParams.get("filter");
      const cursor = url.searchParams.get("cursor");
      if (filter !== null) {
        if (!isActivityFilter(filter)) {
          return queryProblem(url, "invalid activity filter", filter, "filter");
        }
        if (!Number.isInteger(limit) || limit < 1 || limit > 200) {
          return queryProblem(url, "expected 1 to 200", limit, "limit");
        }
        const activity = activityPage(items, entries, filter, limit, cursor);
        return activity
          ? HttpResponse.json(activity)
          : problem(
              400,
              "Bad Request",
              "history cursor is invalid",
              "invalid_cursor"
            );
      }
      const from = Number(cursor ?? 0);
      const page = items.slice(from, from + limit).map(plainSummary);
      const next = from + limit < items.length ? String(from + limit) : "";
      return HttpResponse.json({
        items: page,
        ...(next ? { next_cursor: next } : {}),
      });
    }),
    http.get("/v1/automations/:id/history/:entryId", ({ params }) => {
      const id = String(params.id);
      const key = String(params.entryId);
      if (
        !history
          .get(id)
          ?.some((item) => item.id === key && item.automation_id === id)
      ) {
        return notFound();
      }
      const found = entries.get(key);
      return found ? HttpResponse.json(found) : notFound();
    }),
    http.post("/v1/automations/:id/runs", ({ params }) => {
      const id = String(params.id);
      const automation = automations.get(id);
      if (!automation) {
        return notFound();
      }
      const previous = history.get(id) ?? [];
      if (
        previous.some(
          (item) => item.kind === "run" && item.status === "running"
        )
      ) {
        return problem(
          409,
          "Conflict",
          "automation already has a running run",
          "automation_busy"
        );
      }
      started += 1;
      // Admission precedes value initialization and the first Step.
      const startedAt = new Date().toISOString();
      const run: AutomationRun = {
        id: `arn_01950000-0000-7000-8000-${String(started).padStart(12, "0")}`,
        automation_id: id,
        automation_name: automation.definition.name,
        revision: automation.revision,
        snapshot: automation.definition,
        cause: { kind: "manual" },
        matched_trigger_ids: [],
        started_at: startedAt,
        condition_decision: manualAdmission(id, startedAt),
        data_evidence: "recorded",
        value_initialization: null,
        executions: [],
        status: "running",
      };
      const entry: AutomationHistoryEntry = { kind: "run", run };
      entries.set(run.id, entry);
      history.set(id, [summaryOf(entry), ...previous]);
      return HttpResponse.json(run, {
        status: 202,
        headers: { Location: `/v1/automations/${id}/history/${run.id}` },
      });
    }),
    http.put("/v1/automations/:id", async ({ params, request }) => {
      const body = (await request.json()) as {
        definition: Automation["definition"];
        expected_revision?: number;
      };
      if (!Number.isInteger(body.expected_revision ?? 0)) {
        return problem(
          400,
          "Bad Request",
          "replacement body is invalid",
          "invalid_request_body"
        );
      }
      if ((body.expected_revision ?? 0) < 1) {
        return problem(
          400,
          "Bad Request",
          "expected_revision must be at least 1",
          "invalid_revision"
        );
      }
      const current = automations.get(String(params.id));
      if (!current) {
        return notFound();
      }
      if (body.expected_revision !== current.revision) {
        return revisionConflict();
      }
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
    http.delete("/v1/automations/:id", ({ params, request }) => {
      const url = new URL(request.url);
      const raw = url.searchParams.get("expected_revision");
      if (!raw) {
        return queryProblem(url, "required query parameter is missing", "");
      }
      if (!/^[+-]?\d+$/u.test(raw)) {
        return queryProblem(url, "invalid integer", raw);
      }
      const expected = Number(raw);
      if (expected < 1) {
        return queryProblem(url, "expected number >= 1", expected);
      }
      const current = automations.get(String(params.id));
      if (!current) {
        return notFound();
      }
      if (expected !== current.revision) {
        return revisionConflict();
      }
      automations.delete(current.id);
      return new HttpResponse(null, { status: 204 });
    }),
  ];
};
