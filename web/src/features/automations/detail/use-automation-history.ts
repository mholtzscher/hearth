import { useState } from "react";
import { useSearchParams } from "react-router-dom";

import {
  useAutomationHistoryEntry,
  useAutomationHistoryPage,
} from "../automation-requests";

export const useAutomationHistory = ({
  automationId,
  linkedEntryId: selectedEntryId,
}: {
  automationId: string;
  linkedEntryId: string | undefined;
}) => {
  const [historyCursor, setHistoryCursor] = useState<string | undefined>(
    undefined
  );
  const [searchParams, setSearchParams] = useSearchParams();
  const selectEntry = (entryId: string | undefined) => {
    if (entryId === selectedEntryId) {
      return;
    }
    const next = new URLSearchParams(searchParams);
    if (entryId === undefined) {
      next.delete("history_id");
    } else {
      next.set("history_id", entryId);
    }
    setSearchParams(next);
  };

  const {
    data: history,
    error: historyError,
    loading: historyLoading,
    refresh: refreshHistory,
  } = useAutomationHistoryPage({
    automationId,
    cursor: historyCursor,
    nonce: 0,
  });

  const {
    data: entry,
    error: entryError,
    loading: entryLoading,
    refresh: refreshEntry,
  } = useAutomationHistoryEntry(automationId, selectedEntryId);

  /** Refetch the history summaries and, when an entry is selected, that
      entry's recorded detail too: a Run still executing changes its Step
      statuses after the summary row was read, so refreshing only the list would
      leave the visible detail stale. Explicit user action only; never polled. */
  const refreshHistoryAndSelection = () => {
    void refreshHistory();
    if (selectedEntryId) {
      void refreshEntry();
    }
  };

  /** Move to the next history page and drop the previous page's selection: the
      selected entry belongs to the page being left, so keeping it selected
      would show a detail row that no longer appears in the list. */
  const goToNextHistoryPage = (cursor: string) => {
    setHistoryCursor(cursor);
    selectEntry(undefined);
  };

  return {
    entry,
    entryError,
    entryLoading,
    goToNextHistoryPage,
    history,
    historyError,
    historyLoading,
    refreshHistoryAndSelection,
    selectEntry,
    selectedEntryId,
    setHistoryCursor,
  };
};
