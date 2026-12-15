import { act, cleanup, renderHook, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { setBaseUrl } from "../../api/client";
import { HearthQueryProvider } from "../../api/query-provider";
import type { AutomationHistorySummary } from "../../api/types";
import { useRunHistory } from "./use-run-history";

const run = (minute: number, running = false): AutomationHistorySummary => ({
  id: `arn_${minute}`,
  kind: "run",
  automation_id: "aut_1",
  automation_name: "Porch",
  revision: 1,
  cause: { kind: "manual" },
  recorded_at: new Date(minute * 60_000).toISOString(),
  condition_mode: "not_configured",
  bypass_requested: false,
  status: running ? "running" : "succeeded",
});

const busy = (minute: number): AutomationHistorySummary => ({
  ...run(minute),
  id: `ask_${minute}`,
  kind: "skip",
  reason: "automation_busy",
});

const page = (
  items: AutomationHistorySummary[],
  running: 0 | 1,
  cursor?: string,
  all = items.length,
  skipped = 0
) =>
  Response.json({
    items,
    counts: {
      all,
      problems: skipped,
      completed: all - running - skipped,
      skipped,
      running,
    },
    next_cursor: cursor,
  });

const earlier = (items: AutomationHistorySummary[], cursor?: string) =>
  Response.json({ items, next_cursor: cursor });

const mount = () =>
  renderHook((selected: boolean) => useRunHistory("aut_1", selected), {
    initialProps: false,
    wrapper: HearthQueryProvider,
  });

const advance = async (ms: number) => {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
  });
};

describe(useRunHistory, () => {
  afterEach(() => {
    cleanup();
    setBaseUrl("");
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it("ignores an old continuation even after returning to the same filter", async () => {
    const late = Promise.withResolvers<Response>();
    const fetch = vi
      .spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(page([run(2)], 0, "old", 2))
      .mockReturnValueOnce(late.promise)
      .mockResolvedValueOnce(page([], 0))
      .mockResolvedValueOnce(page([run(3)], 0));
    const { result } = mount();
    await waitFor(() => expect(result.current.hasMore).toBeTruthy());
    let loading: Promise<void>;
    act(() => {
      loading = result.current.loadEarlier();
      void result.current.loadEarlier();
    });
    expect(fetch).toHaveBeenCalledTimes(2);
    act(() => result.current.onFilterChange("problems"));
    await waitFor(() => expect(result.current.status).toBe("ready"));
    expect(result.current).toMatchObject({
      summaries: [],
      loadingEarlier: false,
    });
    act(() => result.current.onFilterChange("all"));
    await waitFor(() =>
      expect(result.current.summaries).toStrictEqual([run(3)])
    );
    await act(async () => {
      late.resolve(earlier([run(1)], "wrong"));
      await loading;
    });
    expect(result.current.summaries).toStrictEqual([run(3)]);
    expect(result.current.hasMore).toBeFalsy();
    expect(
      fetch.mock.calls.map(([url]) => String(url).split("?")[1])
    ).toStrictEqual([
      "limit=50&filter=all",
      "limit=50&cursor=old&filter=all",
      "limit=50&filter=problems",
      "limit=50&filter=all",
    ]);
  });

  it("retries in place and keeps the deepest cursor across new arrivals", async () => {
    const fetch = vi
      .spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(page([run(3)], 0, "a", 3))
      .mockResolvedValueOnce(new Response(null, { status: 503 }))
      .mockResolvedValueOnce(earlier([run(3), run(2)], "b"))
      .mockResolvedValueOnce(page([run(4), run(3)], 0, "new", 4))
      .mockResolvedValueOnce(earlier([run(1)]));
    const { result } = mount();
    await waitFor(() => expect(result.current.hasMore).toBeTruthy());
    await act(() => result.current.loadEarlier());
    expect(result.current.earlierFailed).toBeTruthy();
    await act(() => result.current.loadEarlier());
    expect(result.current.earlierFailed).toBeFalsy();
    await act(() => result.current.refresh());
    await waitFor(() =>
      expect(result.current.summaries[0]).toStrictEqual(run(4))
    );
    await act(() => result.current.loadEarlier());
    expect(result.current).toMatchObject({
      summaries: [run(4), run(3), run(2), run(1)],
      counts: { all: 4 },
      hasMore: false,
    });
    expect(fetch.mock.calls[1][0]).toBe(fetch.mock.calls[2][0]);
    expect(fetch.mock.calls[4][0]).toContain("cursor=b");
  });

  it("polls for hidden or selected activity and stops when both finish", async () => {
    vi.useFakeTimers();
    const fetch = vi
      .spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(page([run(2, true)], 1))
      .mockResolvedValueOnce(page([], 1, undefined, 1))
      .mockResolvedValueOnce(page([], 0))
      .mockResolvedValueOnce(page([], 0));
    const { result, rerender } = mount();
    await advance(10);
    act(() => result.current.onFilterChange("problems"));
    await advance(10);
    expect(result.current.counts?.running).toBe(1);
    await advance(5000);
    expect(result.current.counts?.running).toBe(0);
    await advance(10_000);
    expect(fetch).toHaveBeenCalledTimes(3);
    rerender(true);
    await advance(5010);
    rerender(false);
    await advance(10_000);
    expect(fetch).toHaveBeenCalledTimes(4);
  });

  it("ignores a late running continuation after a zero-count poll and retries the same cursor", async () => {
    vi.useFakeTimers();
    const skips = Array.from({ length: 50 }, (_, i) => busy(51 - i));
    const late = Promise.withResolvers<Response>();
    const fetch = vi
      .spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(page(skips, 1, "older", 51, 50))
      .mockReturnValueOnce(late.promise)
      .mockResolvedValueOnce(page(skips, 0, "older", 51, 50))
      .mockResolvedValueOnce(earlier([run(1)]));
    const { result } = mount();
    await advance(10);
    let loading: Promise<void>;
    act(() => {
      loading = result.current.loadEarlier();
    });
    await advance(5000);
    expect(result.current.counts?.running).toBe(0);
    await act(async () => {
      late.resolve(earlier([run(1, true)]));
      await loading;
    });
    expect(result.current.summaries).toHaveLength(50);
    expect(result.current).toMatchObject({
      loadingEarlier: false,
      hasMore: true,
    });
    await act(() => result.current.loadEarlier());
    expect(fetch.mock.calls[3][0]).toBe(fetch.mock.calls[1][0]);
    expect(result.current.summaries).toStrictEqual([...skips, run(1)]);
  });

  it("rechecks a displaced running row, then only revisits it on a count drop", async () => {
    const fetch = vi
      .spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(page([run(3, true)], 1, "a", 3))
      .mockResolvedValueOnce(earlier([run(2)], "deep"))
      .mockResolvedValueOnce(page([busy(4)], 1, "b", 4, 1))
      .mockResolvedValueOnce(earlier([run(3, true)], "a"))
      .mockResolvedValueOnce(page([busy(4)], 1, "b", 4, 1))
      .mockResolvedValueOnce(page([run(5)], 0, "c", 5, 1))
      .mockResolvedValueOnce(earlier([busy(4)], "b"))
      .mockResolvedValueOnce(earlier([run(3)], "a"))
      .mockResolvedValueOnce(earlier([run(1)]));
    const { result } = mount();
    await waitFor(() => expect(result.current.hasMore).toBeTruthy());
    await act(() => result.current.loadEarlier());
    await act(() => result.current.refresh());
    await waitFor(() => expect(fetch).toHaveBeenCalledTimes(4));
    await act(() => result.current.refresh());
    await waitFor(() => expect(fetch).toHaveBeenCalledTimes(5));
    await act(() => result.current.refresh());
    await waitFor(() =>
      expect(result.current.summaries).toStrictEqual([
        run(5),
        busy(4),
        run(3),
        run(2),
      ])
    );
    await act(() => result.current.loadEarlier());
    expect(fetch.mock.calls[8][0]).toContain("cursor=deep");
    expect(result.current.summaries.at(-1)).toStrictEqual(run(1));
  });

  it("retries a disjoint refresh to overlap even after exhausting history", async () => {
    const old = [run(2), run(1)];
    const arrivals = Array.from({ length: 104 }, (_, index) =>
      run(106 - index)
    );
    const newest = () =>
      Response.json({
        items: arrivals.slice(0, 50),
        counts: {
          all: 106,
          completed: 106,
          running: 0,
          problems: 0,
          skipped: 0,
        },
        next_cursor: "middle",
      });
    const middle = () => earlier(arrivals.slice(50, 100), "bridge");
    const fetch = vi
      .spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(page(old, 0))
      .mockResolvedValueOnce(newest())
      .mockResolvedValueOnce(middle())
      .mockResolvedValueOnce(new Response(null, { status: 503 }))
      .mockResolvedValueOnce(newest())
      .mockResolvedValueOnce(middle())
      .mockResolvedValueOnce(earlier([...arrivals.slice(100), ...old]));
    const { result } = mount();
    await waitFor(() => expect(result.current.status).toBe("ready"));
    await act(() => result.current.refresh());
    await waitFor(() => expect(result.current.refreshFailed).toBeTruthy());
    expect(result.current.summaries).toStrictEqual(old);
    await act(() => result.current.refresh());
    await waitFor(() => expect(result.current.summaries).toHaveLength(106));
    expect(result.current.summaries).toStrictEqual([...arrivals, ...old]);
    expect(result.current.refreshFailed).toBeFalsy();
    expect(result.current.hasMore).toBeFalsy();
    expect(fetch.mock.calls[6][0]).toContain("cursor=bridge");
  });

  it.each(["problems", "completed"] as const)(
    "finds a new %s match below the first 50 when the count grows",
    async (filter) => {
      const problems = filter === "problems";
      const top = Array.from({ length: 50 }, (_, index) =>
        problems ? busy(53 - index) : run(53 - index)
      );
      const match = (minute: number): AutomationHistorySummary =>
        problems
          ? { ...run(minute), kind: "run", status: "failed" }
          : run(minute);
      const first = (finished: boolean) =>
        Response.json({
          items: top,
          counts: {
            all: 53,
            skipped: problems ? 50 : 0,
            running: finished ? 0 : 1,
            completed: problems ? 0 : 52 + Number(finished),
            problems: problems ? 52 + Number(finished) : 0,
          },
          next_cursor: "top",
        });
      const fetch = vi
        .spyOn(globalThis, "fetch")
        .mockResolvedValueOnce(page([], 0))
        .mockResolvedValueOnce(first(false))
        .mockResolvedValueOnce(earlier([match(2), match(1)]))
        .mockResolvedValueOnce(first(true))
        .mockResolvedValueOnce(earlier([match(3), match(2), match(1)]));
      const { result } = mount();
      await waitFor(() => expect(result.current.status).toBe("ready"));
      act(() => result.current.onFilterChange(filter));
      await waitFor(() => expect(result.current.hasMore).toBeTruthy());
      await act(() => result.current.loadEarlier());
      await act(() => result.current.refresh());
      await waitFor(() => expect(result.current.summaries).toHaveLength(53));
      expect(result.current.summaries.slice(50)).toStrictEqual([
        match(3),
        match(2),
        match(1),
      ]);
      expect(fetch.mock.calls[4][0]).toContain(`cursor=top&filter=${filter}`);
      expect(result.current.counts?.[filter]).toBe(53);
    }
  );

  it("replaces a buried running Run when a different Run starts between polls", async () => {
    const next = Promise.withResolvers<Response>();
    const fetch = vi
      .spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(page([busy(3)], 1, "a", 3, 1))
      .mockResolvedValueOnce(earlier([run(2, true), run(1)]))
      .mockResolvedValueOnce(page([run(4, true), busy(3)], 1, "a", 4, 1))
      .mockReturnValueOnce(next.promise);
    const { result } = mount();
    await waitFor(() => expect(result.current.hasMore).toBeTruthy());
    await act(() => result.current.loadEarlier());
    await act(() => result.current.refresh());
    await waitFor(() => expect(fetch).toHaveBeenCalledTimes(4));
    expect(result.current.summaries).toStrictEqual([
      busy(3),
      run(2, true),
      run(1),
    ]);
    next.resolve(earlier([run(2), run(1)]));
    await waitFor(() =>
      expect(result.current.summaries).toStrictEqual([
        run(4, true),
        busy(3),
        run(2),
        run(1),
      ])
    );
    expect(result.current.counts?.running).toBe(1);
  });

  it("replaces the sole Running match and clears it on completion", async () => {
    vi.spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(page([run(1, true)], 1))
      .mockResolvedValueOnce(page([run(1, true)], 1))
      .mockResolvedValueOnce(page([run(2, true)], 1, undefined, 2))
      .mockResolvedValueOnce(page([], 0, undefined, 2));
    const { result } = mount();
    await waitFor(() => expect(result.current.status).toBe("ready"));
    act(() => result.current.onFilterChange("running"));
    await waitFor(() => expect(result.current.status).toBe("ready"));
    await act(() => result.current.refresh());
    await waitFor(() =>
      expect(result.current.summaries).toStrictEqual([run(2, true)])
    );
    await act(() => result.current.refresh());
    await waitFor(() => expect(result.current.summaries).toStrictEqual([]));
    expect(result.current.hasMore).toBeFalsy();
  });

  it("distinguishes initial failure from stale data and resets on Core change", async () => {
    vi.spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(Response.json({ items: [] }))
      .mockResolvedValueOnce(page([run(1)], 0, "old", 2))
      .mockResolvedValueOnce(new Response(null, { status: 503 }))
      .mockResolvedValueOnce(page([run(2)], 0));
    const { result } = mount();
    await waitFor(() => expect(result.current.status).toBe("failed"));
    expect(result.current.refreshFailed).toBeFalsy();
    await act(() => result.current.refresh());
    await waitFor(() => expect(result.current.status).toBe("ready"));
    await act(() => result.current.refresh());
    await waitFor(() => expect(result.current.refreshFailed).toBeTruthy());
    expect(result.current.summaries).toStrictEqual([run(1)]);
    act(() => setBaseUrl("https://next.test"));
    expect(result.current.summaries).toStrictEqual([]);
    await waitFor(() =>
      expect(result.current.summaries).toStrictEqual([run(2)])
    );
    expect(result.current.hasMore).toBeFalsy();
  });
});
