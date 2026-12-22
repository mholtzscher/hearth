import { act, cleanup, renderHook, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import {
  automationJsonSource,
  parseAutomationResponse,
} from "../../api/automation-json";
import { ReadFailure, setBaseUrl } from "../../api/client";
import { HearthQueryProvider } from "../../api/query-provider";
import type { Automation } from "../../api/types";
import {
  AUTOMATION_ID,
  automationFixture,
  entityFixture,
  RUN_ID,
  runFixture,
  SKIP_ID,
  skipFixture,
} from "../../pages/automation-fetch-fake";
import {
  automationReferenceIds,
  checkedAutomationList,
  fetchAutomationHistoryPage,
  replaceEnablement,
  startManualRun,
  useAutomationHistoryEntry,
  useAutomationHistoryPage,
  useEntityLabels,
} from "./automation-requests";

const advance = async (ms: number) => {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
  });
};

describe("Automation requests", () => {
  afterEach(() => {
    cleanup();
    setBaseUrl("");
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it("keeps recorded date and time evidence on manual Runs and Skips", async () => {
    const snapshot = {
      id: "night",
      kind: "date_time" as const,
      time: { start: "22:00", end: "04:05" },
    };
    const decision = (minute: string, result: "true" | "false") => ({
      mode: "evaluated" as const,
      bypass_requested: false as const,
      snapshot,
      evaluation: {
        evaluated_at: `2026-02-01T10:${minute}:00Z`,
        result,
        nodes: [
          {
            id: snapshot.id,
            kind: snapshot.kind,
            result,
            local_time: `2026-02-01T04:${minute}`,
            timezone: "America/Chicago",
            offset_seconds: -21_600,
          },
        ],
      },
    });
    const run = runFixture({
      snapshot: { ...automationFixture().definition, conditions: snapshot },
      condition_decision: decision("00", "true"),
    });
    const entry = {
      kind: "skip",
      skip: skipFixture({
        reason: "conditions_false",
        condition_decision: decision("05", "false"),
      }),
    };
    vi.spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(Response.json(run))
      .mockResolvedValueOnce(Response.json(entry));
    await expect(startManualRun(AUTOMATION_ID)).resolves.toStrictEqual(run);
    const { result } = renderHook(
      () => useAutomationHistoryEntry(AUTOMATION_ID, SKIP_ID),
      { wrapper: HearthQueryProvider }
    );
    await waitFor(() => expect(result.current.data).toStrictEqual(entry));
  });

  it.each([1, 2])(
    "reads %i confirmations and resolves Skip Entities",
    async (count) => {
      const ids = ["dryer", "door"].slice(0, count);
      const stages = ids.map((entity_id) => ({
        entity_id,
        comparisons: [{ value_pointer: "", operator: "eq", operand: true }],
        for_seconds: 1,
      }));
      const evidence = {
        trigger_id: "done",
        stages: [1, 3].slice(0, count).map((second) => ({
          started_at: `2026-12-21T10:00:0${second}Z`,
          due_at: `2026-12-21T10:00:0${second + 1}Z`,
          confirmed_at: `2026-12-21T10:00:0${second + 1}Z`,
        })),
      };
      const entry = {
        kind: "skip",
        skip: {
          ...skipFixture(),
          cause: { kind: "sequence", evidence },
          matched_triggers: [{ id: "done", kind: "sequence", stages }],
        },
      };
      vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(Response.json(entry));
      const { result } = renderHook(
        () => useAutomationHistoryEntry(AUTOMATION_ID, SKIP_ID),
        { wrapper: HearthQueryProvider }
      );
      await waitFor(() => expect(result.current.data).toStrictEqual(entry));
      expect(
        automationReferenceIds(undefined, result.current.data, null)
      ).toStrictEqual(ids);
    }
  );

  it("reads a compact sequence cause on history summaries", async () => {
    const row = {
      id: SKIP_ID,
      kind: "skip",
      recorded_at: "2026-12-21T10:00:04Z",
      reason: "automation_busy",
      cause: { kind: "sequence" },
    };
    vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(
      Response.json({ items: [row] })
    );
    await expect(
      fetchAutomationHistoryPage(AUTOMATION_ID, undefined, 50)
    ).resolves.toStrictEqual({ items: [row] });
  });

  it.each([
    { kind: "sequence" },
    {
      kind: "sequence",
      evidence: {
        trigger_id: "done",
        stages: [
          {
            started_at: "2026-12-21T10:00:01Z",
            due_at: "2026-12-21T10:00:02Z",
            confirmed_at: "2026-12-21T10:00:02Z",
          },
        ],
        deadline: "2026-12-21T10:00:03Z",
      },
    },
  ])("rejects missing or invalid full sequence evidence %#", async (cause) => {
    vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(
      Response.json({
        kind: "run",
        run: { ...runFixture(), cause },
      })
    );
    const { result } = renderHook(
      () => useAutomationHistoryEntry(AUTOMATION_ID, RUN_ID),
      { wrapper: HearthQueryProvider }
    );
    await waitFor(() =>
      expect(result.current.error).toBeInstanceOf(ReadFailure)
    );
  });

  it("rejects a choose without branches inside a list definition", () => {
    const automation = automationFixture();
    Object.assign(automation.definition, {
      steps: [{ id: "missing-arms", kind: "choose" }],
    });
    expect(() => checkedAutomationList({ items: [automation] })).toThrow(
      ReadFailure
    );
  });

  it("rejects a retained snapshot with a malformed nested arm", async () => {
    const run = runFixture();
    vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(
      Response.json({
        kind: "run",
        run: {
          ...run,
          snapshot: {
            ...run.snapshot,
            steps: [
              {
                id: "outer",
                kind: "choose",
                branches: [
                  {
                    id: "b",
                    conditions: { id: "c", kind: "expression", expr: "true" },
                    steps: [{ id: "inner", kind: "unsupported" }],
                  },
                ],
              },
            ],
          },
        },
      })
    );
    const { result } = renderHook(
      () => useAutomationHistoryEntry(AUTOMATION_ID, RUN_ID),
      { wrapper: HearthQueryProvider }
    );
    await waitFor(() =>
      expect(result.current.error).toBeInstanceOf(ReadFailure)
    );
    expect(result.current.data).toBeNull();
  });

  it("blocks an enablement PUT when changing true to false exceeds the byte limit", async () => {
    const definition = JSON.stringify({
      ...automationFixture().definition,
      enabled: true,
    });
    const padding = " ".repeat(
      131_072 - new TextEncoder().encode(definition).length
    );
    const current = parseAutomationResponse<Automation>(
      `{"revision":1,"definition":${definition.slice(0, -1)}${padding}}}`
    );
    const fetch = vi.spyOn(globalThis, "fetch");
    await expect(replaceEnablement(current, false)).rejects.toThrow(
      "Automation definitions must fit within 131,072 bytes."
    );
    expect(fetch).not.toHaveBeenCalled();
  });

  it.each([{}, automationFixture({ id: "another" })])(
    "does not publish or repeat an unconfirmed enablement PUT %#",
    async (body) => {
      const current = parseAutomationResponse<Automation>(
        JSON.stringify(automationFixture())
      );
      const fetch = vi
        .spyOn(globalThis, "fetch")
        .mockResolvedValueOnce(Response.json(body));
      await expect(replaceEnablement(current, false)).rejects.toThrow(
        ReadFailure
      );
      expect(fetch).toHaveBeenCalledOnce();
      expect(fetch.mock.calls[0][1]?.method).toBe("PUT");
    }
  );

  it.each([
    {},
    { ...runFixture(), status: undefined },
    { ...runFixture(), completed_at: undefined },
    { ...runFixture(), automation_id: "another" },
  ])("treats an invalid manual Run response as uncertain %#", async (body) => {
    const fetch = vi
      .spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(Response.json(body, { status: 202 }));
    await expect(startManualRun(AUTOMATION_ID)).rejects.toThrow(
      "Hearth couldn't confirm the Run. Check history before running again."
    );
    expect(fetch).toHaveBeenCalledOnce();
    expect(fetch.mock.calls[0][1]?.method).toBe("POST");
  });

  const counts = { all: 2, problems: 1, completed: 1, skipped: 0, running: 0 };
  const failed = {
    id: RUN_ID,
    kind: "run",
    status: "failed",
    cause: { kind: "manual" },
    recorded_at: "2026-05-01T10:00:00Z",
    started_at: "2026-05-01T12:00:00.123456789+02:00",
    completed_at: "2026-05-01T10:00:02Z",
    context: "command_failed",
  };

  it("continues a filtered page without requiring counts again", async () => {
    const fetch = vi
      .spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(Response.json({ items: [failed] }));
    await expect(
      fetchAutomationHistoryPage(AUTOMATION_ID, "a/+", 1, undefined, "problems")
    ).resolves.toStrictEqual({ items: [failed] });
    expect(fetch.mock.calls[0][0]).toBe(
      `/v1/automations/${AUTOMATION_ID}/history?limit=1&cursor=a%2F%2B&filter=problems`
    );
  });

  it.each([
    undefined,
    { all: 0 },
    { ...counts, problems: -1 },
    { ...counts, skipped: 0.5 },
  ])("rejects missing or invalid first-page counts %#", async (invalid) => {
    vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(
      Response.json({ items: [], counts: invalid })
    );
    await expect(
      fetchAutomationHistoryPage(AUTOMATION_ID, undefined, 50, undefined, "all")
    ).rejects.toThrow(ReadFailure);
  });

  it.each([
    { ...failed, context: "unknown" },
    { ...failed, started_at: "yesterday" },
    { ...failed, completed_at: null },
    { ...failed, kind: "skip", reason: "automation_busy" },
  ])("rejects invalid Activity evidence %#", async (item) => {
    vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(
      Response.json({ items: [item], counts })
    );
    await expect(
      fetchAutomationHistoryPage(AUTOMATION_ID, undefined, 50, undefined, "all")
    ).rejects.toThrow(ReadFailure);
  });

  it("restarts the same page on nonce changes and refreshes the active cursor", async () => {
    const fetch = vi.spyOn(globalThis, "fetch").mockImplementation(() => {
      const page = Response.json({ items: [] });
      return Promise.resolve(page);
    });
    const { result, rerender } = renderHook(
      (input) =>
        useAutomationHistoryPage({ automationId: AUTOMATION_ID, ...input }),
      {
        initialProps: { cursor: "opaque/+", nonce: 0 },
        wrapper: HearthQueryProvider,
      }
    );
    await waitFor(() => expect(result.current.data).not.toBeNull());
    rerender({ cursor: "opaque/+", nonce: 1 });
    expect(result.current.data).toBeNull();
    await waitFor(() => expect(result.current.data).not.toBeNull());
    rerender({ cursor: "other", nonce: 1 });
    await waitFor(() => expect(result.current.data).not.toBeNull());
    await act(() => result.current.refresh());
    const path = `/v1/automations/${AUTOMATION_ID}/history?limit=50&cursor=`;
    expect(fetch.mock.calls.map(([url]) => url)).toStrictEqual([
      `${path}opaque%2F%2B`,
      `${path}opaque%2F%2B`,
      `${path}other`,
      `${path}other`,
    ]);
  });

  it("polls only the selected entry and keeps it available when polling stops", async () => {
    vi.useFakeTimers();
    const fetch = vi.spyOn(globalThis, "fetch").mockImplementation(() => {
      const run = runFixture();
      return Promise.resolve(Response.json({ kind: "run", run }));
    });
    const { result, rerender } = renderHook(
      (interval: number | null) =>
        useAutomationHistoryEntry(AUTOMATION_ID, RUN_ID, interval),
      { initialProps: 100 as number | null, wrapper: HearthQueryProvider }
    );
    await advance(110);
    expect(fetch).toHaveBeenCalledTimes(2);
    rerender(null);
    await advance(500);
    expect(fetch).toHaveBeenCalledTimes(2);
    expect(result.current.data?.kind).toBe("run");
    await act(() => result.current.refresh());
    expect(fetch).toHaveBeenCalledTimes(3);
  });

  it.each([
    null,
    { ...runFixture().executions[0], sequence: "0" },
    { ...runFixture().executions[0], step_id: null },
    { ...runFixture().executions[0], kind: "unsupported" },
    { ...runFixture().executions[0], evidence: null },
    {
      ...runFixture().executions[0],
      kind: "if",
      evidence: {
        outcome: "then",
        evaluations: [{ evaluation: { result: "true", nodes: [null] } }],
      },
    },
  ])("rejects malformed execution evidence %#", async (row) => {
    vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(
      Response.json({
        kind: "run",
        run: { ...runFixture(), executions: [row] },
      })
    );
    const { result } = renderHook(
      () => useAutomationHistoryEntry(AUTOMATION_ID, RUN_ID),
      { wrapper: HearthQueryProvider }
    );
    await waitFor(() =>
      expect(result.current.error).toBeInstanceOf(ReadFailure)
    );
    expect(result.current.data).toBeNull();
  });

  it("keeps the exact last Run when refreshed execution evidence is invalid", async () => {
    const run = runFixture();
    const source = JSON.stringify({ kind: "run", run }).replace(
      '"sequence":0',
      '"sequence":0,"extra":9007199254740993'
    );
    vi.spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(new Response(source))
      .mockResolvedValueOnce(
        Response.json({ kind: "run", run: { ...run, executions: [null] } })
      );
    const { result } = renderHook(
      () => useAutomationHistoryEntry(AUTOMATION_ID, RUN_ID),
      { wrapper: HearthQueryProvider }
    );
    await waitFor(() => expect(result.current.data?.kind).toBe("run"));
    const previous = result.current.data;
    await act(() => result.current.refresh());
    await waitFor(() =>
      expect(result.current.error).toBeInstanceOf(ReadFailure)
    );
    expect(result.current.data).toBe(previous);
    if (previous?.kind !== "run") {
      throw new Error("Expected a retained Run");
    }
    expect(automationJsonSource(previous.run.executions[0])).toContain(
      "9007199254740993"
    );
  });

  it("rejects a null matched Trigger on a Skip", async () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(
      Response.json({
        kind: "skip",
        skip: { ...skipFixture(), matched_triggers: [null] },
      })
    );
    const { result } = renderHook(
      () => useAutomationHistoryEntry(AUTOMATION_ID, SKIP_ID),
      { wrapper: HearthQueryProvider }
    );
    await waitFor(() =>
      expect(result.current.error).toBeInstanceOf(ReadFailure)
    );
    expect(result.current.data).toBeNull();
  });

  it("drops labels on Core change and keeps Entity names when Devices fail", async () => {
    const entity = entityFixture();
    const device = { id: entity.device_id, name: "Remote" };
    vi.spyOn(globalThis, "fetch").mockImplementation((url) => {
      const next = String(url).startsWith("https://next.test");
      if (String(url).includes("/devices")) {
        return Promise.resolve(
          next
            ? new Response(null, { status: 503 })
            : Response.json({ items: [device] })
        );
      }
      return Promise.resolve(
        Response.json({ items: [next ? { ...entity, name: "New" } : entity] })
      );
    });
    const { result } = renderHook(() => useEntityLabels([entity.id]), {
      wrapper: HearthQueryProvider,
    });
    await waitFor(() =>
      expect(result.current.get(entity.id)).toBe(`Remote (${entity.name})`)
    );
    act(() => setBaseUrl("https://next.test"));
    expect(result.current.size).toBe(0);
    await waitFor(() => expect(result.current.get(entity.id)).toBe("New"));
  });
});
