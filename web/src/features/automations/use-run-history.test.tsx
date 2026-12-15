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

const page = (
  items: AutomationHistorySummary[],
  running: 0 | 1,
  cursor?: string,
  all = items.length
) =>
  Response.json({
    items,
    counts: {
      all,
      problems: 0,
      completed: all - running,
      skipped: 0,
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
      .mockResolvedValueOnce(page([run(3)], 0, "first", 3))
      .mockResolvedValueOnce(earlier([run(2)], "old"))
      .mockReturnValueOnce(late.promise)
      .mockResolvedValueOnce(page([], 0))
      .mockResolvedValueOnce(page([run(4)], 0, "new", 4));
    const { result } = mount();
    await waitFor(() => expect(result.current.hasMore).toBeTruthy());
    await act(() => result.current.loadEarlier());
    await waitFor(() => expect(result.current.summaries).toHaveLength(2));
    let loading: Promise<void>;
    act(() => {
      loading = result.current.loadEarlier();
      void result.current.loadEarlier();
    });
    await waitFor(() => expect(result.current.loadingEarlier).toBeTruthy());
    act(() => result.current.onFilterChange("problems"));
    await waitFor(() => expect(result.current.status).toBe("ready"));
    expect(result.current).toMatchObject({
      summaries: [],
      loadingEarlier: false,
    });
    act(() => result.current.onFilterChange("all"));
    await waitFor(() =>
      expect(result.current.summaries).toStrictEqual([run(4)])
    );
    await act(async () => {
      late.resolve(earlier([run(1)], "wrong"));
      await loading;
    });
    expect(result.current.summaries).toStrictEqual([run(4)]);
    expect(result.current.hasMore).toBeTruthy();
    expect(
      fetch.mock.calls.map(([url]) => String(url).split("?")[1])
    ).toStrictEqual([
      "limit=50&filter=all",
      "limit=50&cursor=first&filter=all",
      "limit=50&cursor=old&filter=all",
      "limit=50&filter=problems",
      "limit=50&filter=all",
    ]);
  });

  it("retries an earlier page and keeps the last complete range on refresh failure", async () => {
    const fetch = vi
      .spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(page([run(2)], 1, "old", 2))
      .mockResolvedValueOnce(new Response(null, { status: 503 }))
      .mockResolvedValueOnce(earlier([run(1, true)]))
      .mockResolvedValueOnce(page([run(3)], 0, "new", 3))
      .mockResolvedValueOnce(new Response(null, { status: 503 }))
      .mockResolvedValueOnce(page([run(3)], 0, "new", 3))
      .mockResolvedValueOnce(earlier([run(2)], "displaced"));
    const { result } = mount();
    await waitFor(() => expect(result.current.hasMore).toBeTruthy());
    await act(() => result.current.loadEarlier());
    await waitFor(() => expect(result.current.earlierFailed).toBeTruthy());
    expect(result.current.refreshFailed).toBeFalsy();
    await act(() => result.current.loadEarlier());
    await waitFor(() => expect(result.current.summaries).toHaveLength(2));
    expect(fetch.mock.calls[1][0]).toBe(fetch.mock.calls[2][0]);

    await act(() => result.current.refresh());
    await waitFor(() => expect(result.current.refreshFailed).toBeTruthy());
    expect(result.current).toMatchObject({
      summaries: [run(2), run(1, true)],
      counts: { all: 2, running: 1 },
      earlierFailed: false,
    });
    await act(() => result.current.refresh());
    await waitFor(() =>
      expect(result.current).toMatchObject({
        summaries: [run(3), run(2)],
        counts: { all: 3, running: 0 },
        refreshFailed: false,
        hasMore: true,
      })
    );
    expect(fetch.mock.calls.slice(5).map(([url]) => url)).toStrictEqual([
      "/v1/automations/aut_1/history?limit=50&filter=all",
      "/v1/automations/aut_1/history?limit=50&cursor=new&filter=all",
    ]);
  });

  it("keeps a stale notice through a successful append until refresh succeeds", async () => {
    vi.spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(page([run(2)], 0, "old", 2))
      .mockResolvedValueOnce(new Response(null, { status: 503 }))
      .mockResolvedValueOnce(earlier([run(1)]))
      .mockResolvedValueOnce(page([run(3), run(2), run(1)], 0));
    const { result } = mount();
    await waitFor(() => expect(result.current.hasMore).toBeTruthy());
    await act(() => result.current.refresh());
    await waitFor(() => expect(result.current.refreshFailed).toBeTruthy());
    await act(() => result.current.loadEarlier());
    await waitFor(() => expect(result.current.summaries).toHaveLength(2));
    expect(result.current.refreshFailed).toBeTruthy();
    await act(() => result.current.refresh());
    await waitFor(() => expect(result.current.refreshFailed).toBeFalsy());
  });

  it("waits for an earlier page before retrying refresh across both pages", async () => {
    const pending = Promise.withResolvers<Response>();
    const fetch = vi
      .spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(page([run(2)], 0, "old", 2))
      .mockResolvedValueOnce(new Response(null, { status: 503 }))
      .mockReturnValueOnce(pending.promise)
      .mockResolvedValueOnce(page([run(3)], 0, "fresh", 3))
      .mockResolvedValueOnce(earlier([run(2), run(1)]));
    const { result } = mount();
    await waitFor(() => expect(result.current.hasMore).toBeTruthy());
    await act(() => result.current.refresh());
    await waitFor(() => expect(result.current.refreshFailed).toBeTruthy());
    act(() => {
      void result.current.loadEarlier();
    });
    await waitFor(() => expect(result.current.loadingEarlier).toBeTruthy());
    await act(() => result.current.refresh());
    expect(fetch).toHaveBeenCalledTimes(3);
    expect(fetch.mock.calls[2][1]?.signal).toMatchObject({ aborted: false });
    pending.resolve(earlier([run(1)]));
    await waitFor(() =>
      expect(result.current).toMatchObject({
        summaries: [run(3), run(2), run(1)],
        refreshFailed: false,
        loadingEarlier: false,
      })
    );
    expect(fetch.mock.calls.slice(3).map(([url]) => url)).toStrictEqual([
      "/v1/automations/aut_1/history?limit=50&filter=all",
      "/v1/automations/aut_1/history?limit=50&cursor=fresh&filter=all",
    ]);
  });

  it("keeps an earlier retry through a successful poll", async () => {
    vi.useFakeTimers();
    vi.spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(page([run(2, true)], 1, "old", 2))
      .mockResolvedValueOnce(new Response(null, { status: 503 }))
      .mockResolvedValueOnce(page([run(2)], 0, "new", 2))
      .mockResolvedValueOnce(earlier([run(1)]));
    const { result } = mount();
    await advance(10);
    await act(() => result.current.loadEarlier());
    await advance(10);
    expect(result.current.earlierFailed).toBeTruthy();
    await advance(5000);
    expect(result.current).toMatchObject({
      summaries: [run(2)],
      earlierFailed: true,
      refreshFailed: false,
    });
    await act(() => result.current.loadEarlier());
    await advance(10);
    expect(result.current).toMatchObject({
      summaries: [run(2), run(1)],
      earlierFailed: false,
    });
  });

  it("loads earlier from the fresh cursor when requested during a poll", async () => {
    vi.useFakeTimers();
    const poll = Promise.withResolvers<Response>();
    const fetch = vi
      .spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(page([run(2, true)], 1, "old", 2))
      .mockReturnValueOnce(poll.promise)
      .mockResolvedValueOnce(earlier([run(2), run(1)]));
    const { result } = mount();
    await advance(5010);
    expect(fetch).toHaveBeenCalledTimes(2);
    expect(result.current.loadingEarlier).toBeFalsy();
    act(() => {
      void result.current.loadEarlier();
    });
    expect(result.current.loadingEarlier).toBeTruthy();
    poll.resolve(page([run(3)], 0, "fresh", 3));
    await advance(10);
    await advance(10);
    expect(fetch.mock.calls[2][0]).toContain("cursor=fresh&filter=all");
    expect(result.current).toMatchObject({
      summaries: [run(3), run(2), run(1)],
      loadingEarlier: false,
    });
  });

  it("drops a queued earlier request when the filter changes", async () => {
    vi.useFakeTimers();
    const poll = Promise.withResolvers<Response>();
    const fetch = vi
      .spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(page([run(2, true)], 1, "old", 2))
      .mockReturnValueOnce(poll.promise)
      .mockResolvedValueOnce(page([run(1)], 0, "other", 2));
    const { result } = mount();
    await advance(5010);
    act(() => {
      void result.current.loadEarlier();
    });
    act(() => result.current.onFilterChange("completed"));
    await advance(10);
    poll.resolve(page([run(3)], 0, "fresh", 3));
    await advance(10);
    expect(fetch).toHaveBeenCalledTimes(3);
    expect(result.current).toMatchObject({
      filter: "completed",
      summaries: [run(1)],
      loadingEarlier: false,
    });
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

  it("retries invalid first-page counts and resets on Core change", async () => {
    vi.spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(Response.json({ items: [] }))
      .mockResolvedValueOnce(page([run(1)], 0, "old", 2))
      .mockResolvedValueOnce(page([run(2)], 0));
    const { result } = mount();
    await waitFor(() => expect(result.current.status).toBe("failed"));
    expect(result.current.refreshFailed).toBeFalsy();
    await act(() => result.current.refresh());
    await waitFor(() => expect(result.current.status).toBe("ready"));
    expect(result.current.summaries).toStrictEqual([run(1)]);
    act(() => setBaseUrl("https://next.test"));
    expect(result.current.summaries).toStrictEqual([]);
    await waitFor(() =>
      expect(result.current.summaries).toStrictEqual([run(2)])
    );
    expect(result.current.hasMore).toBeFalsy();
  });
});
