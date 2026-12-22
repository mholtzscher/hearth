import { CancelledError } from "@tanstack/react-query";
import { afterEach, assert, describe, expect, it, vi } from "vitest";

import {
  automationJsonSource,
  parseAutomationResponse,
  serializeAutomationEnablement,
} from "../../api/automation-json";
import { createHearthQueryClient } from "../../api/query-client";
import type { Automation } from "../../api/types";
import {
  allAutomationsOptions,
  automationDetailOptions,
  automationDetailSchema,
  automationHistoryKey,
  automationListKey,
  invalidateAutomationHistory,
  reconcileAutomation,
  reconcileAutomationRemoval,
} from "./automation-queries";
import { readAutomationDocument } from "./document";

const id = "aut_example";
const response = (revision: number, n: string) =>
  `{"id":"${id}","revision":${revision},"created_at":"now","updated_at":"now","definition":{"name":"Exact","enabled":false,"variables":{"n":${n}},"triggers":[],"steps":[{"id":"d","kind":"delay","duration_ms":1}]}}`;

describe("Automation queries", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("reads date and time in admission and nested branch conditions", async () => {
    const leaf = {
      id: "evening",
      kind: "date_time",
      time: { start: "15:00", end: "21:00" },
    };
    const detail = JSON.parse(response(1, "3"));
    const definition = {
      ...detail.definition,
      conditions: leaf,
      steps: [
        {
          id: "pick",
          kind: "choose",
          branches: [
            {
              id: "night",
              conditions: { id: "group", kind: "any", children: [leaf] },
              steps: detail.definition.steps,
            },
          ],
        },
      ],
    };
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(Response.json({ ...detail, definition }))
    );
    const client = createHearthQueryClient();
    const result = await client.fetchQuery(automationDetailOptions(1, id));
    expect(result.definition).toStrictEqual(definition);
    expect(
      automationDetailSchema.safeParse({
        ...detail,
        definition: { ...definition, conditions: { ...leaf, months: [13] } },
      }).success
    ).toBeFalsy();
  });

  it.each([
    { stage: 1, rearming: "true" },
    { stage: 0 },
    { stage: 9 },
    { stage: 1.5 },
    { stage: 2, due_at: null },
    { stage: 2, deadline: "later" },
  ])("rejects malformed sequence progress %j", (status) => {
    const detail = JSON.parse(response(1, "3"));
    expect(
      automationDetailSchema.safeParse({
        ...detail,
        sequence_statuses: [{ trigger_id: "dryer", ...status }],
      }).success
    ).toBeFalsy();
  });

  it("accepts one rearming stage and rejects windows and stage metadata", () => {
    const stage = {
      entity_id: "power",
      for_seconds: 15,
      comparisons: [{ value_pointer: "", operator: "eq", operand: true }],
    };
    const detail = JSON.parse(response(1, "3"));
    const sequence = { id: "dryer", kind: "sequence", stages: [stage] };
    const accepts = (trigger: unknown) =>
      automationDetailSchema.safeParse({
        ...detail,
        definition: {
          ...detail.definition,
          enabled: true,
          triggers: [trigger],
        },
        sequence_statuses: [{ trigger_id: "dryer", stage: 1, rearming: true }],
      }).success;
    expect(accepts(sequence)).toBeTruthy();
    expect(accepts({ ...sequence, within_seconds: 5 })).toBeFalsy();
    expect(
      accepts({ ...sequence, stages: [{ ...stage, id: "x" }] })
    ).toBeFalsy();
    expect(
      accepts({ ...sequence, stages: [{ ...stage, kind: "stage" }] })
    ).toBeFalsy();
  });

  it("reads timing progress while keeping exact stage values in edits", async () => {
    const stage =
      '{"entity_id":"power","for_seconds":15,"comparisons":[{"value_pointer":"","operator":"gt","operand":1.0000000000000001}]}';
    const status = {
      trigger_id: "dryer",
      stage: 2,
      due_at: "2026-12-21T15:00:00.123456789Z",
      deadline: "2026-12-21T17:00:00Z",
    };
    const body = response(1, "3")
      .replace('"enabled":false', '"enabled":true')
      .replace(
        '"triggers":[]',
        `"triggers":[{"id":"dryer","kind":"sequence","stages":[${stage},${stage}]}]`
      )
      .replace(
        '"definition":',
        `"sequence_statuses":[${JSON.stringify(status)}],"definition":`
      );
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(body)));
    const client = createHearthQueryClient();
    const detail = await client.fetchQuery(automationDetailOptions(1, id));
    expect(detail.sequence_statuses).toStrictEqual([status]);
    const update = serializeAutomationEnablement(detail, false);
    expect(update).toContain(`[${stage},${stage}]`);
    expect(update).not.toContain("sequence_statuses");
    expect(
      automationDetailSchema.safeParse(JSON.parse(body.replace(stage, "null")))
        .success
    ).toBeFalsy();
  });

  it.each([
    "null",
    "{}",
    response(1, "3").replace('"triggers":[]', '"triggers":null'),
    response(1, "3").replace('"kind":"delay"', '"kind":false'),
    response(1, "3").replace(
      '"kind":"delay"',
      '"kind":"choose","branches":[{"id":"b","steps":[]}]'
    ),
    response(1, "3").replace(
      '"kind":"delay"',
      '"kind":"if","conditions":{"id":"c","kind":"expression","expr":"true"},"then":[{"id":"nested","kind":"choose","branches":[{"id":"b","steps":[]}]}]'
    ),
    response(1, "3").replace('"kind":"delay"', '"kind":"if","then":[]'),
  ])("rejects malformed Automation detail: %s", async (body) => {
    const client = createHearthQueryClient();
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(body)));
    await expect(
      client.fetchQuery(automationDetailOptions(1, id))
    ).rejects.toMatchObject({
      kind: "invalid-response",
      message: "Hearth returned an invalid Automation detail.",
    });
  });

  it("passes a future leaf Step and its exact source to the unsupported drawing fallback", async () => {
    const client = createHearthQueryClient();
    const body = response(1, "9007199254740993").replace(
      '{"id":"d","kind":"delay","duration_ms":1}',
      '{"id":"beam","kind":"teleport"}'
    );
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(body)));
    const automation = await client.fetchQuery(automationDetailOptions(1, id));
    const source = automationJsonSource(automation.definition);
    expect(source).toContain('{"id":"beam","kind":"teleport"}');
    expect(source).toContain("9007199254740993");
    expect(() => readAutomationDocument(source)).toThrow(Error);
    expect(automationDetailSchema.safeParse(automation).success).toBeFalsy();
  });

  it.each(["refresh", "reconcile"])(
    "retains the new exact integer for enablement after %s",
    async (action) => {
      const client = createHearthQueryClient();
      const options = automationDetailOptions(1, id);
      const updated = response(2, "9007199254740993");
      vi.stubGlobal(
        "fetch",
        vi
          .fn()
          .mockResolvedValueOnce(new Response(response(1, "9007199254740992")))
          .mockResolvedValueOnce(new Response(updated))
      );
      await client.fetchQuery(options);
      await (action === "refresh"
        ? client.fetchQuery(options)
        : reconcileAutomation(
            client,
            1,
            parseAutomationResponse<Automation>(updated)
          ));
      const cached = client.getQueryData(options.queryKey);
      assert(cached);
      const body = serializeAutomationEnablement(cached, true);
      expect(body).toContain('"expected_revision":2');
      expect(body).toContain('"enabled":true');
      expect(body).toContain('"n":9007199254740993');
    }
  );

  it("cancels older detail and list reads before publishing a save", async () => {
    const client = createHearthQueryClient();
    const options = automationDetailOptions(1, id);
    const list = [...automationListKey(1), "all"];
    const pending = Promise.withResolvers<Response>();
    const started = Promise.withResolvers<AbortSignal>();
    vi.stubGlobal("fetch", (_url: string, init: { signal: AbortSignal }) => {
      started.resolve(init.signal);
      return pending.promise;
    });
    const detailRead = client.fetchQuery(options);
    const listRead = client.fetchQuery({
      queryKey: list,
      queryFn: () => pending.promise,
    });
    const signal = await started.promise;
    const saved = parseAutomationResponse<Automation>(response(2, "4"));
    await reconcileAutomation(client, 1, saved);
    pending.resolve(new Response(response(1, "3")));
    await expect(detailRead).rejects.toBeInstanceOf(CancelledError);
    await expect(listRead).rejects.toBeInstanceOf(CancelledError);
    expect(signal.aborted).toBeTruthy();
    expect(client.getQueryData(options.queryKey)).toBe(saved);
    expect(client.getQueryState(list)?.isInvalidated).toBeTruthy();
  });

  it("drops a removed Automation before the library refresh can finish", async () => {
    const client = createHearthQueryClient();
    const { queryKey } = allAutomationsOptions(1);
    const kept = { id: "aut_other", definition: { name: "Goodnight" } };
    const list = { items: [kept, { id, definition: { name: "Hallway" } }] };
    client.setQueryData(queryKey, list);
    const pending = Promise.withResolvers<typeof list>();
    const read = client.fetchQuery({
      queryKey,
      queryFn: () => pending.promise,
    });

    await reconcileAutomationRemoval(client, 1, id);
    pending.resolve(list);
    await read;
    expect(client.getQueryData(queryKey)?.items).toStrictEqual([kept]);
    expect(client.getQueryState(queryKey)?.isInvalidated).toBeTruthy();
  });

  it("invalidates history and latest runs only for the initiating Core and Automation", async () => {
    const client = createHearthQueryClient();
    const page = [...automationHistoryKey(1, id), "summaries", "cursor"];
    const latest = [...automationHistoryKey(1, id), "latest"];
    const entry = [...automationHistoryKey(1, id), "detail", "ask_previous"];
    const other = [...automationHistoryKey(1, "aut_other"), "latest"];
    const previous = [...automationHistoryKey(0, id), "summaries"];
    for (const key of [page, latest, entry, other, previous]) {
      client.setQueryData(key, []);
    }
    await invalidateAutomationHistory(client, 1, id);
    expect(client.getQueryState(page)?.isInvalidated).toBeTruthy();
    expect(client.getQueryState(latest)?.isInvalidated).toBeTruthy();
    expect(client.getQueryState(entry)?.isInvalidated).toBeFalsy();
    expect(client.getQueryState(other)?.isInvalidated).toBeFalsy();
    expect(client.getQueryState(previous)?.isInvalidated).toBeFalsy();
  });
});
