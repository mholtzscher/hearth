import { useQueryClient } from "@tanstack/react-query";
import { useLayoutEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";

import type { AutomationRun } from "../../../api/types.ts";
import { invalidateAutomationHistory } from "../automation-queries";
import { blockedSkipId, startManualRun } from "../automation-requests";

export const useAutomationActions = ({
  automationId,
  baseVersion,
  selectEntry,
  setHistoryCursor,
}: {
  automationId: string;
  baseVersion: number;
  selectEntry: (entryId: string | undefined) => void;
  setHistoryCursor: (cursor: string | undefined) => void;
}) => {
  const client = useQueryClient();
  const [runStarting, setRunStarting] = useState(false);
  const [startedRun, setStartedRun] = useState<AutomationRun | null>(null);
  const [runError, setRunError] = useState<Error | null>(null);
  const active = useRef(true);
  // The user can navigate history while a manual Run is being admitted.
  const latestSelectEntry = useRef(selectEntry);
  useLayoutEffect(() => {
    latestSelectEntry.current = selectEntry;
    active.current = true;
    return () => {
      active.current = false;
    };
  }, [selectEntry]);

  /** Start exactly one manual Run. Each accepted POST creates a distinct Run
      and the endpoint has no idempotency key, so this issues at most one
      request and never retries an ambiguous failure. */
  const runNow = async () => {
    setRunStarting(true);
    setRunError(null);
    setStartedRun(null);
    let run: AutomationRun | null = null;
    let failure: Error | null = null;
    try {
      run = await startManualRun(automationId);
    } catch (error_) {
      failure = error_ instanceof Error ? error_ : new Error(String(error_));
    }
    if (run || blockedSkipId(failure)) {
      if (active.current) {
        // Detach the old page before refetching active history.
        flushSync(() => {
          setStartedRun(run);
          setHistoryCursor(undefined);
        });
        latestSelectEntry.current(undefined);
      }
      void invalidateAutomationHistory(client, baseVersion, automationId);
    }
    if (!active.current) {
      return;
    }
    setRunStarting(false);
    if (failure) {
      setRunError(failure);
    }
  };

  return {
    runError,
    runNow,
    runStarting,
    startedRun,
  };
};
