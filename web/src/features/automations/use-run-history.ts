import { useEffect, useRef, useState } from "react";

import { useBaseUrlVersion } from "../../api/client";
import type {
  ActivityFilter,
  ActivityPage,
  AutomationHistorySummary,
} from "../../api/types";
import {
  fetchAutomationHistoryPage,
  HISTORY_PAGE_LIMIT,
  useAutomationHistoryPage,
} from "./automation-requests";
import { historyRecheck, mergeHistoryRows } from "./history-rows";

interface View {
  automationId: string;
  version: number;
  filter: ActivityFilter;
}

interface History {
  view: View;
  first: ActivityPage | null;
  rows: AutomationHistorySummary[];
  cursor?: string;
  earlier: "idle" | "loading" | "failed";
  recheck: { page: ActivityPage; through: string } | null;
  refreshFailed: boolean;
}

const emptyHistory = (view: View): History => ({
  view,
  first: null,
  rows: [],
  earlier: "idle",
  recheck: null,
  refreshFailed: false,
});

const readEarlier = (view: View, cursor: string, signal: AbortSignal) =>
  fetchAutomationHistoryPage(
    view.automationId,
    cursor,
    HISTORY_PAGE_LIMIT,
    signal,
    view.filter
  );

const revalidate = (
  view: View,
  { page, through }: NonNullable<History["recheck"]>,
  signal: AbortSignal
) => {
  const items = [...page.items];
  const follow = async (cursor: string): Promise<ActivityPage> => {
    const next = await readEarlier(view, cursor, signal);
    signal.throwIfAborted();
    items.push(...next.items);
    if (next.next_cursor && !next.items.some((row) => row.id === through)) {
      return follow(next.next_cursor);
    }
    return { items, next_cursor: next.next_cursor };
  };
  return page.next_cursor ? follow(page.next_cursor) : page;
};

const refreshed = (
  history: History,
  first: ActivityPage,
  loaded: ActivityPage = first
): History => {
  const end = history.rows.at(-1);
  const coversEnd =
    !loaded.next_cursor ||
    !end ||
    loaded.items.some((row) => row.id === end.id);
  return {
    ...history,
    first,
    rows: coversEnd
      ? loaded.items
      : mergeHistoryRows(loaded.items, history.rows),
    cursor: coversEnd ? loaded.next_cursor : history.cursor,
    recheck: null,
    refreshFailed: false,
  };
};

// Commit rows, cursor and counts together. A failed walk retries against
// the last complete range, not its partially refreshed prefix.
const startRefresh = (history: History, page: ActivityPage): History => {
  const { first, rows, view } = history;
  const through = first && historyRecheck(view.filter, rows, first, page);
  return through
    ? { ...history, recheck: { page, through }, refreshFailed: false }
    : refreshed(history, page);
};

/** Page one owns global counts. Older reads retain their own keyset position. */
export const useRunHistory = (automationId: string, polling: boolean) => {
  const version = useBaseUrlVersion();
  const [history, setHistory] = useState(() =>
    emptyHistory({ automationId, version, filter: "all" })
  );
  const { view, first, recheck } = history;
  const { filter } = view;
  const latest = recheck?.page ?? first;
  const active = polling || Boolean(latest?.counts?.running);
  const checking = Boolean(recheck) && !history.refreshFailed;
  const request = useAutomationHistoryPage({
    automationId,
    filter,
    cursor: undefined,
    nonce: 0,
    intervalMs: active && !checking ? 5000 : null,
  });

  if (view.version !== version || view.automationId !== automationId) {
    setHistory(emptyHistory({ automationId, version, filter: "all" }));
  } else if (request.data && request.data !== latest) {
    setHistory(startRefresh(history, request.data));
  }

  useEffect(() => {
    if (!recheck) {
      return;
    }
    const controller = new AbortController();
    const refreshBoundary = async () => {
      try {
        const loaded = await revalidate(view, recheck, controller.signal);
        if (!controller.signal.aborted) {
          setHistory((current) =>
            current.recheck === recheck
              ? refreshed(current, recheck.page, loaded)
              : current
          );
        }
      } catch {
        if (!controller.signal.aborted) {
          setHistory((current) =>
            current.recheck === recheck
              ? { ...current, refreshFailed: true }
              : current
          );
        }
      }
    };
    void refreshBoundary();
    return () => controller.abort();
  }, [view, recheck]);

  const pending = useRef<{ view: View; controller: AbortController } | null>(
    null
  );
  useEffect(
    () => () => {
      if (pending.current?.view === view) {
        pending.current.controller.abort();
        pending.current = null;
      }
    },
    [view]
  );
  const { cursor } = history;
  const loadEarlier = async () => {
    if (!cursor || pending.current || checking) {
      return;
    }
    const controller = new AbortController();
    pending.current = { view, controller };
    setHistory((current) => ({ ...current, earlier: "loading" }));
    try {
      const page = await readEarlier(view, cursor, controller.signal);
      setHistory((current) => {
        if (current.view !== view) {
          return current;
        }
        const newest = current.recheck?.page ?? current.first;
        if (
          newest !== latest &&
          newest?.counts?.running === 0 &&
          page.items.some(
            (row) => row.kind === "run" && row.status === "running"
          )
        ) {
          return { ...current, earlier: "idle" };
        }
        return {
          ...current,
          rows: mergeHistoryRows(current.rows, page.items),
          cursor: page.next_cursor,
          earlier: "idle",
        };
      });
    } catch {
      setHistory((current) =>
        current.view === view ? { ...current, earlier: "failed" } : current
      );
    }
    if (pending.current?.controller === controller) {
      pending.current = null;
    }
  };

  const onFilterChange = (next: ActivityFilter) => {
    if (next !== filter) {
      setHistory(emptyHistory({ ...view, filter: next }));
    }
  };
  let status: "loading" | "failed" | "ready" = "ready";
  if (!first) {
    status = request.error ? "failed" : "loading";
  }
  const refreshFailed =
    history.refreshFailed || Boolean(first && request.error);
  return {
    summaries: history.rows,
    filter,
    counts: first?.counts,
    onFilterChange,
    refreshFailed,
    status,
    hasMore: Boolean(cursor),
    loadingEarlier: history.earlier === "loading" || checking,
    earlierFailed: history.earlier === "failed",
    loadEarlier,
    refresh: request.refresh,
  };
};
