export interface ReadRequest {
  key: string;
  kind: "state" | "series";
  load: (signal: AbortSignal, to: Date) => Promise<unknown>;
}
export interface ReadSnapshot {
  data?: unknown;
  error?: Error;
  loading: boolean;
}
interface Entry {
  request: ReadRequest;
  snapshot: ReadSnapshot;
  listeners: Set<() => void>;
  controller?: AbortController;
  backgrounded?: boolean;
  requestedTo?: number;
  pendingTo?: Date;
  /** refreshState asked for a read while one was in flight; one more read follows it. */
  followUp?: boolean;
  /** refreshState callers waiting for this entry's next completed read. */
  waiters: (() => void)[];
}
export const emptySnapshot: ReadSnapshot = { loading: true };

const now = (): Date => new Date(Math.floor(Date.now() / 1000) * 1000);
const visible = (): boolean => document.visibilityState !== "hidden";
const settle = (entry: Entry): void => {
  const waiters = entry.waiters.splice(0);
  for (const resolve of waiters) {
    resolve();
  }
};

/** A connection owns one cache. Cards and formatting never own refresh work. */
export class ReadCache {
  private entries = new Map<string, Entry>();
  private stateTimer?: ReturnType<typeof setInterval>;
  private fastTimer?: ReturnType<typeof setInterval>;
  /** Boosted State keys and how many holders ask for each; see boost. */
  private boosted = new Map<string, number>();
  private seriesTimer?: ReturnType<typeof setTimeout>;
  private listening = false;
  private seriesRefreshQueued = false;

  snapshot(key: string): ReadSnapshot {
    return this.entries.get(key)?.snapshot ?? emptySnapshot;
  }

  subscribe(request: ReadRequest, listener: () => void): () => void {
    let entry = this.entries.get(request.key);
    if (!entry) {
      entry = {
        request,
        snapshot: emptySnapshot,
        listeners: new Set(),
        waiters: [],
      };
      this.entries.set(request.key, entry);
    }
    entry.listeners.add(listener);
    if (entry.listeners.size === 1) {
      if (request.kind === "series") {
        this.queueSeriesRefresh();
      } else {
        void this.read(entry, now());
      }
    }
    this.start();
    return () => {
      entry.listeners.delete(listener);
      if (entry.listeners.size === 0) {
        entry.controller?.abort();
        this.entries.delete(request.key);
        settle(entry);
      }
      if (this.entries.size === 0) {
        this.stop();
      }
    };
  }

  /**
   * Re-reads a subscribed State entry every second, while the page is visible,
   * until the returned release is called. Holders are counted, so several cards
   * can boost one Entity. A key with no subscribed entry reads nothing.
   */
  boost(key: string): () => void {
    this.boosted.set(key, (this.boosted.get(key) ?? 0) + 1);
    this.scheduleFast();
    let released = false;
    return () => {
      if (released) {
        return;
      }
      released = true;
      const count = (this.boosted.get(key) ?? 1) - 1;
      if (count > 0) {
        this.boosted.set(key, count);
      } else {
        this.boosted.delete(key);
      }
      this.scheduleFast();
    };
  }

  dispose(): void {
    this.boosted.clear();
    this.stop();
    for (const entry of this.entries.values()) {
      entry.controller?.abort();
      settle(entry);
    }
    this.entries.clear();
  }

  /**
   * Re-reads every subscribed State entry now, even while the page is hidden.
   * A read already in flight may have started before the change being
   * confirmed, so one more read follows it. Resolves once each of those reads
   * has settled, successfully or not, or its entry is gone. Never rejects.
   */
  async refreshState(): Promise<void> {
    const to = now();
    const waits: Promise<void>[] = [];
    for (const entry of this.entries.values()) {
      if (entry.request.kind !== "state") {
        continue;
      }
      const waiter = Promise.withResolvers<undefined>();
      entry.waiters.push(() => waiter.resolve(undefined));
      waits.push(waiter.promise);
      if (entry.controller) {
        entry.followUp = true;
      } else {
        void this.read(entry, to, true);
      }
    }
    await Promise.all(waits);
  }

  private queueSeriesRefresh(): void {
    if (this.seriesRefreshQueued) {
      return;
    }
    this.seriesRefreshQueued = true;
    queueMicrotask(() => {
      this.seriesRefreshQueued = false;
      const to = now();
      for (const entry of this.entries.values()) {
        if (entry.request.kind === "series") {
          void this.read(entry, to);
        }
      }
    });
  }
  private refresh = (): void => {
    if (!visible()) {
      return;
    }
    const to = now();
    for (const entry of this.entries.values()) {
      void this.read(entry, to);
    }
  };
  private visibility = (): void => {
    if (visible()) {
      this.refresh();
      this.schedule();
    } else {
      this.clearTimers();
      for (const entry of this.entries.values()) {
        entry.backgrounded = Boolean(entry.controller);
      }
    }
  };
  private start(): void {
    if (this.listening) {
      return;
    }
    this.listening = true;
    window.addEventListener("focus", this.refresh);
    window.addEventListener("online", this.refresh);
    document.addEventListener("visibilitychange", this.visibility);
    this.schedule();
  }
  private schedule(): void {
    this.clearTimers();
    if (!visible()) {
      return;
    }
    this.stateTimer = setInterval(() => {
      const to = now();
      for (const entry of this.entries.values()) {
        if (entry.request.kind === "state") {
          void this.read(entry, to);
        }
      }
    }, 10_000);
    const series = () => {
      const to = new Date(Math.floor(Date.now() / 60_000) * 60_000);
      for (const entry of this.entries.values()) {
        if (entry.request.kind === "series") {
          void this.read(entry, to);
        }
      }
      this.seriesTimer = setTimeout(series, 60_000 - (Date.now() % 60_000));
    };
    this.seriesTimer = setTimeout(series, 60_000 - (Date.now() % 60_000));
    this.scheduleFast();
  }
  private scheduleFast(): void {
    clearInterval(this.fastTimer);
    this.fastTimer = undefined;
    if (this.boosted.size === 0 || !this.listening || !visible()) {
      return;
    }
    this.fastTimer = setInterval(() => {
      const to = now();
      for (const key of this.boosted.keys()) {
        const entry = this.entries.get(key);
        if (entry?.request.kind === "state") {
          void this.read(entry, to);
        }
      }
    }, 1000);
  }
  private clearTimers(): void {
    clearInterval(this.stateTimer);
    clearTimeout(this.seriesTimer);
    clearInterval(this.fastTimer);
    this.fastTimer = undefined;
  }
  private stop(): void {
    this.clearTimers();
    window.removeEventListener("focus", this.refresh);
    window.removeEventListener("online", this.refresh);
    document.removeEventListener("visibilitychange", this.visibility);
    this.listening = false;
  }
  private async read(entry: Entry, to: Date, forced = false): Promise<void> {
    if (!forced && !visible()) {
      return;
    }
    // A suspended read may never settle. The new read also covers any
    // queued Command refresh, whose waiters stay attached to the entry.
    if (entry.backgrounded && visible()) {
      entry.controller?.abort();
      entry.controller = undefined;
      entry.pendingTo = undefined;
      entry.followUp = false;
    }
    if (entry.controller) {
      if (
        entry.request.kind === "series" &&
        entry.requestedTo !== to.getTime()
      ) {
        entry.pendingTo = to;
      }
      return;
    }
    const controller = new AbortController();
    entry.backgrounded = !visible();
    entry.controller = controller;
    entry.requestedTo = to.getTime();
    try {
      const data = await entry.request.load(controller.signal, to);
      if (!controller.signal.aborted) {
        entry.snapshot = { data, loading: false };
      }
    } catch (error) {
      if (!controller.signal.aborted) {
        entry.snapshot = {
          data: entry.snapshot.data,
          loading: false,
          error: error instanceof Error ? error : new Error("Read failed"),
        };
      }
    } finally {
      if (!controller.signal.aborted) {
        entry.controller = undefined;
        for (const listener of entry.listeners) {
          listener();
        }
        const pending = entry.pendingTo;
        entry.pendingTo = undefined;
        if (entry.followUp) {
          entry.followUp = false;
          void this.read(entry, now(), true);
        } else {
          settle(entry);
          if (pending) {
            void this.read(entry, pending);
          }
        }
      }
    }
  }
}
