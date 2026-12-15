import { setupServer } from "msw/node";
import { describe, expect, it } from "vitest";

import revisions from "../../contracts/automations/v1/revisions.json";
import type { ActivityPage, AutomationHistorySummary } from "../src/api/types";
import { hallwayWeek, summaryOf } from "./automation-history-fixtures";
import {
  hallwayFailed,
  hallwaySkipped,
  hallwaySucceeded,
  id,
} from "./automation-run-fixtures";
import {
  goodnightAutomationId,
  hallwayAutomationId,
  householdAutomationHandlers,
} from "./household-automation-fixtures";

const collection = new URL("/v1/automations", window.location.href);
const headers = { "Content-Type": "application/json" };

type RevisionStep = (typeof revisions.steps)[number];

const problems = new Map(Object.entries(revisions.problems));

const expectedProblem = (name: string | undefined) => {
  const problem = problems.get(name ?? "");
  if (!problem) {
    throw new Error(`Missing revision problem: ${name}`);
  }
  return "$schema" in problem
    ? { ...problem, $schema: new URL(problem.$schema, collection).href }
    : problem;
};

const applyStep = async (path: string, step: RevisionStep) => {
  const url = new URL(path);
  if (step.method === "DELETE" && step.expected_revision !== undefined) {
    url.searchParams.set("expected_revision", String(step.expected_revision));
  }
  const response = await fetch(url, {
    method: step.method,
    headers,
    body:
      step.method === "PUT"
        ? JSON.stringify({
            definition: { ...revisions.definition, name: step.name },
            expected_revision: step.expected_revision,
          })
        : undefined,
  });
  const reply =
    response.status === 204 ? await response.text() : await response.json();
  const read = await fetch(path);
  const saved = await read.json();
  return {
    status: response.status,
    reply: response.ok
      ? reply
      : { media: response.headers.get("content-type"), body: reply },
    readStatus: read.status,
    saved,
  };
};

describe(householdAutomationHandlers, () => {
  it("finds a failure behind 50 successes and pages tied Skips with global counts", async ({
    onTestFinished,
  }) => {
    const failure = summaryOf(hallwayFailed);
    const successes = Array.from({ length: 50 }, (_, index) => ({
      ...summaryOf(hallwaySucceeded),
      id: id("arn", 100 + index),
    }));
    const { automation_id, automation_name, cause, revision } =
      summaryOf(hallwaySkipped);
    const busy = (n: number): AutomationHistorySummary => ({
      automation_id,
      automation_name,
      cause,
      revision,
      kind: "skip",
      reason: "automation_busy",
      id: id("ask", n),
      recorded_at: "2026-11-05T22:30:00Z",
      condition_mode: "not_evaluated",
      bypass_requested: false,
    });
    const server = setupServer(
      ...householdAutomationHandlers({
        history: {
          [hallwayAutomationId]: [...successes, failure, busy(1), busy(2)],
        },
      })
    );
    server.listen({ onUnhandledRequest: "error" });
    onTestFinished(() => server.close());

    const path = `${collection}/${hallwayAutomationId}/history`;
    const response = await fetch(`${path}?filter=problems&limit=2`);
    const first: ActivityPage = await response.json();
    expect(first.counts).toStrictEqual({
      all: 53,
      problems: 3,
      skipped: 2,
      running: 0,
      completed: 50,
    });
    expect(first.items).toMatchObject([
      {
        id: failure.id,
        started_at: failure.recorded_at,
        completed_at: "2026-11-06T22:30:06Z",
        context: "command_failed",
      },
      busy(2),
    ]);
    const next = await fetch(
      `${path}?filter=problems&limit=2&cursor=${first.next_cursor}`
    );
    await expect(next.json()).resolves.toStrictEqual({ items: [busy(1)] });
    const wrong = await fetch(
      `${collection}/${goodnightAutomationId}/history?filter=all&cursor=${first.next_cursor}`
    );
    expect(wrong.status).toBe(400);
    await expect(wrong.json()).resolves.toMatchObject({
      code: "invalid_cursor",
    });
  });

  it("keeps evidence exclusive to Activity and counts independent of matches", async ({
    onTestFinished,
  }) => {
    const server = setupServer(...householdAutomationHandlers());
    server.listen({ onUnhandledRequest: "error" });
    onTestFinished(() => server.close());
    const path = `${collection}/${hallwayAutomationId}/history`;
    const running = await fetch(`${path}?filter=running`);
    await expect(running.json()).resolves.toMatchObject({
      items: [{ context: "waiting", started_at: "2026-11-09T09:56:00Z" }],
      counts: { all: 8, problems: 1, skipped: 1, running: 1, completed: 5 },
    });
    const plain = await fetch(`${path}?limit=1`);
    await expect(plain.json()).resolves.toStrictEqual({
      items: hallwayWeek.slice(0, 1),
      next_cursor: "1",
    });
    const empty = await fetch(
      `${collection}/${goodnightAutomationId}/history?filter=skipped`
    );
    await expect(empty.json()).resolves.toMatchObject({
      items: [],
      counts: { all: 9, problems: 3, skipped: 0 },
    });
  });

  it("preserves the current Automation until a revision-matched retry", async ({
    onTestFinished,
  }) => {
    const server = setupServer(...householdAutomationHandlers());
    server.listen({ onUnhandledRequest: "error" });
    onTestFinished(() => server.close());

    const created = await fetch(collection, {
      method: "POST",
      headers,
      body: JSON.stringify(revisions.definition),
    });
    expect(created.status).toBe(201);
    const initial = await created.json();
    expect(initial.revision).toBe(1);
    expect(initial.definition).toStrictEqual(revisions.definition);
    const path = `${collection}/${initial.id}`;

    // Finish each read-back before the next write can change the record.
    expect(revisions.steps.length).toBeGreaterThan(0);
    type Observation = Awaited<ReturnType<typeof applyStep>>;
    let sequence = Promise.resolve<Observation[]>([]);
    for (const step of revisions.steps) {
      sequence = sequence.then(async (observations) => {
        observations.push(await applyStep(path, step));
        return observations;
      });
    }
    const observations = await sequence;

    let current = initial;
    const expected = revisions.steps.map((step) => {
      if (step.status === 204) {
        return {
          status: 204,
          reply: "",
          readStatus: 404,
          saved: revisions.problems.notFound,
        };
      }
      if (step.status === 200) {
        current = {
          ...current,
          revision: step.revision,
          definition: { ...revisions.definition, name: step.name },
        };
        return { status: 200, reply: current, readStatus: 200, saved: current };
      }
      return {
        status: step.status,
        reply: {
          media: "application/problem+json",
          body: expectedProblem(step.problem),
        },
        readStatus: 200,
        saved: current,
      };
    });
    expect(observations).toStrictEqual(expected);
  });
});
