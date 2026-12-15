import { useInfiniteQuery } from "@tanstack/react-query";
import { useEffect, useEffectEvent, useMemo, useRef, useState } from "react";

import { useBaseUrlVersion } from "../../api/client";
import { coreRead } from "../../api/core-read";
import type { ActivityFilter, ActivityPage } from "../../api/types";
import { automationHistoryKey } from "./automation-queries";
import {
  fetchAutomationHistoryPage,
  HISTORY_PAGE_LIMIT,
} from "./automation-requests";

interface PageContext {
  signal: AbortSignal;
  pageParam: string | undefined;
}

/** Page one owns global counts, including Runs hidden by the current filter. */
export const useRunHistory = (automationId: string, polling: boolean) => {
  const version = useBaseUrlVersion();
  const [filter, setFilter] = useState<ActivityFilter>("all");
  const query = useInfiniteQuery({
    queryKey: [
      ...automationHistoryKey(version, automationId),
      "summaries",
      "activity",
      filter,
    ],
    initialPageParam: undefined as string | undefined,
    queryFn: coreRead<ActivityPage, PageContext>((signal, { pageParam }) =>
      fetchAutomationHistoryPage(
        automationId,
        pageParam,
        HISTORY_PAGE_LIMIT,
        signal,
        filter
      )
    ),
    getNextPageParam: (page) => page.next_cursor || undefined,
    refetchInterval: ({ state }) =>
      polling || state.data?.pages[0].counts?.running ? 5000 : false,
    structuralSharing: false,
  });

  const pages = query.data?.pages;
  // Appending preserves page one. Only a complete refresh replaces it.
  const first = pages?.[0];
  const [stalePage, setStalePage] = useState<ActivityPage>();
  const [earlierFailed, setEarlierFailed] = useState(false);
  const [loadingEarlier, setLoadingEarlier] = useState(false);
  const queued = useRef<"earlier" | "refresh" | null>(null);
  const { fetchNextPage, hasNextPage, isFetching, isRefetchError } = query;
  if (isRefetchError && !isFetching && stalePage !== first) {
    setStalePage(first);
  }

  const append = async () => {
    if (hasNextPage) {
      const result = await fetchNextPage({ cancelRefetch: false });
      setEarlierFailed(result.isFetchNextPageError);
    }
    setLoadingEarlier(false);
  };
  const refresh = async () => {
    await query.refetch({ cancelRefetch: false });
  };

  // TanStack shares one request across the range. Run the opposite operation
  // once it settles, using the latest cursor and number of loaded pages.
  const dispatchQueued = useEffectEvent(() => {
    const next = queued.current;
    queued.current = null;
    if (next === "earlier") {
      void append();
    } else {
      void refresh();
    }
  });
  useEffect(() => {
    if (queued.current && !isFetching) {
      dispatchQueued();
    }
  }, [isFetching]);

  const summaries = useMemo(
    () => pages?.flatMap((page) => page.items) ?? [],
    [pages]
  );
  let status: "loading" | "failed" | "ready" = "ready";
  if (!pages) {
    status = query.isError && !query.isFetching ? "failed" : "loading";
  }
  return {
    summaries,
    filter,
    counts: first?.counts,
    onFilterChange: (next: ActivityFilter) => {
      if (next !== filter) {
        setFilter(next);
        queued.current = null;
        setLoadingEarlier(false);
        setEarlierFailed(false);
        setStalePage(undefined);
      }
    },
    refreshFailed: Boolean(first && first === stalePage),
    status,
    hasMore: hasNextPage,
    loadingEarlier,
    earlierFailed,
    loadEarlier: async () => {
      setLoadingEarlier(true);
      if (query.isRefetching) {
        queued.current = "earlier";
      } else {
        await append();
      }
    },
    refresh: async () => {
      if (query.isFetchingNextPage) {
        queued.current = "refresh";
      } else {
        await refresh();
      }
    },
  };
};
