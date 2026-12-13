import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ReadCache } from "./cache";
import type { ReadRequest } from "./cache";

type Load = ReadRequest["load"];

const deferredLoad = () => {
  const resolves: ((value: unknown) => void)[] = [];
  const load = vi.fn<Load>(() => {
    const deferred = Promise.withResolvers<unknown>();
    resolves.push(deferred.resolve);
    return deferred.promise;
  });
  return { load, resolves };
};

describe("shared view reads", () => {
  let cache: ReadCache;
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-11-01T10:00:13Z"));
    cache = new ReadCache();
  });
  afterEach(() => {
    cache.dispose();
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it("shares subscriptions, refreshes State at ten seconds, and disposes the final subscriber", async () => {
    const load = vi.fn<Load>().mockResolvedValue({ reading: 1 });
    const request: ReadRequest = { key: "state:one", kind: "state", load };
    const a = cache.subscribe(request, vi.fn<() => void>());
    const b = cache.subscribe(request, vi.fn<() => void>());
    await vi.advanceTimersByTimeAsync(0);
    expect(load).toHaveBeenCalledOnce();
    await vi.advanceTimersByTimeAsync(10_000);
    expect(load).toHaveBeenCalledTimes(2);
    a();
    await vi.advanceTimersByTimeAsync(10_000);
    expect(load).toHaveBeenCalledTimes(3);
    b();
    await vi.advanceTimersByTimeAsync(20_000);
    expect(load).toHaveBeenCalledTimes(3);
  });

  it("re-reads a boosted State entry every second until every holder releases it", async () => {
    const boosted = vi.fn<Load>().mockResolvedValue(1);
    const other = vi.fn<Load>().mockResolvedValue(2);
    cache.subscribe(
      { key: "state:cover", kind: "state", load: boosted },
      vi.fn<() => void>()
    );
    cache.subscribe(
      { key: "state:other", kind: "state", load: other },
      vi.fn<() => void>()
    );
    await vi.advanceTimersByTimeAsync(0);
    const first = cache.boost("state:cover");
    const second = cache.boost("state:cover");
    await vi.advanceTimersByTimeAsync(3000);
    expect(boosted).toHaveBeenCalledTimes(4);
    expect(other).toHaveBeenCalledOnce();
    first();
    first();
    await vi.advanceTimersByTimeAsync(1000);
    expect(boosted).toHaveBeenCalledTimes(5);
    second();
    await vi.advanceTimersByTimeAsync(5000);
    expect(boosted).toHaveBeenCalledTimes(5);
  });

  it("uses one minute boundary for all series and retains successful data after failure", async () => {
    const one = vi.fn<Load>().mockResolvedValue("retained");
    const two = vi.fn<Load>().mockResolvedValue("other");
    cache.subscribe(
      { key: "series:one", kind: "series", load: one },
      vi.fn<() => void>()
    );
    cache.subscribe(
      { key: "series:two", kind: "series", load: two },
      vi.fn<() => void>()
    );
    await vi.advanceTimersByTimeAsync(0);
    expect(one.mock.calls[0][1].toISOString()).toBe("2026-11-01T10:00:13.000Z");
    one.mockRejectedValue(new Error("network"));
    await vi.advanceTimersByTimeAsync(47_000);
    expect(one.mock.calls[1][1].toISOString()).toBe("2026-11-01T10:01:00.000Z");
    expect(two.mock.calls[1][1]).toStrictEqual(one.mock.calls[1][1]);
    expect(cache.snapshot("series:one").data).toBe("retained");
    expect(cache.snapshot("series:one").error?.message).toBe("network");
  });

  it.each(["state", "series"] as const)(
    "replaces a stalled %s read on return and ignores its late result",
    async (kind) => {
      const visibility = vi.spyOn(document, "visibilityState", "get");
      const { load, resolves } = deferredLoad();
      const updates: unknown[] = [];
      cache.subscribe({ key: kind, kind, load }, () => {
        updates.push(cache.snapshot(kind).data);
      });
      await vi.advanceTimersByTimeAsync(0);
      visibility.mockReturnValue("hidden");
      document.dispatchEvent(new Event("visibilitychange"));
      await vi.advanceTimersByTimeAsync(60_000);
      expect(load).toHaveBeenCalledOnce();

      visibility.mockReturnValue("visible");
      document.dispatchEvent(new Event("visibilitychange"));
      window.dispatchEvent(new Event("focus"));
      expect(load).toHaveBeenCalledTimes(2);
      expect(load.mock.calls[0][0].aborted).toBeTruthy();
      resolves[1]("fresh");
      await vi.advanceTimersByTimeAsync(0);
      expect(updates).toStrictEqual(["fresh"]);

      resolves[0]("stale");
      await vi.advanceTimersByTimeAsync(0);
      expect(updates).toStrictEqual(["fresh"]);
    }
  );

  it("pauses hidden refreshes, resumes immediately, and aborts an outstanding read on disposal", async () => {
    let visible = "visible";
    vi.spyOn(document, "visibilityState", "get").mockImplementation(
      () => visible as DocumentVisibilityState
    );
    const load = vi.fn<Load>().mockResolvedValue(1);
    cache.subscribe(
      { key: "state:one", kind: "state", load },
      vi.fn<() => void>()
    );
    await vi.advanceTimersByTimeAsync(0);
    visible = "hidden";
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(60_000);
    expect(load).toHaveBeenCalledOnce();
    visible = "visible";
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(0);
    expect(load).toHaveBeenCalledTimes(2);
    const pending = vi.fn<Load>(() => Promise.withResolvers<unknown>().promise);
    cache.subscribe(
      { key: "pending", kind: "state", load: pending },
      vi.fn<() => void>()
    );
    cache.dispose();
    expect(pending.mock.calls[0][0].aborted).toBeTruthy();
  });
});

describe("refreshing State after a Command", () => {
  let cache: ReadCache;
  beforeEach(() => {
    vi.useFakeTimers();
    cache = new ReadCache();
  });
  afterEach(() => {
    cache.dispose();
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it("reads every State entry at once and leaves series alone", async () => {
    const state = vi.fn<Load>().mockResolvedValue("state");
    const series = vi.fn<Load>().mockResolvedValue("series");
    cache.subscribe(
      { key: "state:one", kind: "state", load: state },
      vi.fn<() => void>()
    );
    cache.subscribe(
      { key: "series:one", kind: "series", load: series },
      vi.fn<() => void>()
    );
    await vi.advanceTimersByTimeAsync(0);
    const done = vi.fn<() => void>();
    const refreshed = cache.refreshState();
    void (async () => {
      await refreshed;
      done();
    })();
    await vi.advanceTimersByTimeAsync(0);
    expect(state).toHaveBeenCalledTimes(2);
    expect(series).toHaveBeenCalledOnce();
    expect(done).toHaveBeenCalledWith();
  });

  it("settles a Command refresh started while hidden with the foreground read", async () => {
    const visibility = vi.spyOn(document, "visibilityState", "get");
    visibility.mockReturnValue("hidden");
    const { load, resolves } = deferredLoad();
    cache.subscribe(
      { key: "state:one", kind: "state", load },
      vi.fn<() => void>()
    );
    const refreshed = cache.refreshState();
    expect(load).toHaveBeenCalledOnce();

    visibility.mockReturnValue("visible");
    document.dispatchEvent(new Event("visibilitychange"));
    expect(load).toHaveBeenCalledTimes(2);
    expect(load.mock.calls[0][0].aborted).toBeTruthy();

    resolves[1]("confirmed");
    await refreshed;
    expect(cache.snapshot("state:one").data).toBe("confirmed");
  });

  it("keeps a queued Command refresh waiting for the foreground read", async () => {
    const visibility = vi.spyOn(document, "visibilityState", "get");
    const { load, resolves } = deferredLoad();
    cache.subscribe(
      { key: "state:one", kind: "state", load },
      vi.fn<() => void>()
    );
    visibility.mockReturnValue("hidden");
    document.dispatchEvent(new Event("visibilitychange"));
    const done = vi.fn<() => void>();
    const refreshed = cache.refreshState();
    void (async () => {
      await refreshed;
      done();
    })();
    visibility.mockReturnValue("visible");
    document.dispatchEvent(new Event("visibilitychange"));
    expect(load).toHaveBeenCalledTimes(2);

    resolves[0]("stale");
    await vi.advanceTimersByTimeAsync(0);
    window.dispatchEvent(new Event("focus"));
    expect(load).toHaveBeenCalledTimes(2);
    expect(done).not.toHaveBeenCalled();

    resolves[1]("confirmed");
    await refreshed;
    expect(cache.snapshot("state:one").data).toBe("confirmed");
    expect(load).toHaveBeenCalledTimes(2);
  });

  it("follows a read already in flight with one more", async () => {
    const { load, resolves } = deferredLoad();
    cache.subscribe(
      { key: "state:one", kind: "state", load },
      vi.fn<() => void>()
    );
    await vi.advanceTimersByTimeAsync(0);
    expect(load).toHaveBeenCalledOnce();
    const done = vi.fn<() => void>();
    const refreshed = cache.refreshState();
    void (async () => {
      await refreshed;
      done();
    })();
    resolves[0]("before the change");
    await vi.advanceTimersByTimeAsync(0);
    expect(load).toHaveBeenCalledTimes(2);
    expect(done).not.toHaveBeenCalled();
    expect(cache.snapshot("state:one").data).toBe("before the change");
  });

  it("resolves the refresh after the followed-up read lands", async () => {
    const { load, resolves } = deferredLoad();
    cache.subscribe(
      { key: "state:one", kind: "state", load },
      vi.fn<() => void>()
    );
    await vi.advanceTimersByTimeAsync(0);
    const done = vi.fn<() => void>();
    const refreshed = cache.refreshState();
    void (async () => {
      await refreshed;
      done();
    })();
    resolves[0]("before the change");
    await vi.advanceTimersByTimeAsync(0);
    resolves[1]("after the change");
    await vi.advanceTimersByTimeAsync(0);
    expect(cache.snapshot("state:one").data).toBe("after the change");
    expect(done).toHaveBeenCalledWith();
  });

  it("reads while the page is hidden and settles when a read fails", async () => {
    vi.spyOn(document, "visibilityState", "get").mockReturnValue("hidden");
    const load = vi.fn<Load>().mockRejectedValue(new Error("network"));
    cache.subscribe(
      { key: "state:one", kind: "state", load },
      vi.fn<() => void>()
    );
    await vi.advanceTimersByTimeAsync(0);
    expect(load).not.toHaveBeenCalled();
    await expect(cache.refreshState()).resolves.toBeUndefined();
    expect(load).toHaveBeenCalledOnce();
  });

  it("settles when the entry's last subscriber leaves during the read", async () => {
    const { load } = deferredLoad();
    const stop = cache.subscribe(
      { key: "state:one", kind: "state", load },
      vi.fn<() => void>()
    );
    await vi.advanceTimersByTimeAsync(0);
    const done = vi.fn<() => void>();
    const refreshed = cache.refreshState();
    void (async () => {
      await refreshed;
      done();
    })();
    stop();
    await vi.advanceTimersByTimeAsync(0);
    expect(done).toHaveBeenCalledWith();
  });
});
