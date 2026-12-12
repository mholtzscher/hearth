import { setupServer } from "msw/node";
import { describe, expect, it } from "vitest";

import revisions from "../../contracts/automations/v1/revisions.json";
import { householdAutomationHandlers } from "./household-automation-fixtures";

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
