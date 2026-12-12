import { useQueryClient } from "@tanstack/react-query";
import { useLayoutEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";

import { ApiError } from "../../../api/client.ts";
import { problemCode } from "../../../api/problem.ts";
import type { Automation, AutomationRun } from "../../../api/types.ts";
import {
  invalidateAutomationHistory,
  reconcileAutomation,
} from "../automation-queries";
import {
  blockedSkipId,
  replaceEnablement,
  startManualRun,
} from "../automation-requests";

export const useAutomationActions = ({
  automation,
  automationId,
  baseVersion,
  refresh,
  selectEntry,
  setHistoryCursor,
}: {
  automation: Automation | null;
  automationId: string;
  baseVersion: number;
  refresh: () => Promise<boolean>;
  selectEntry: (entryId: string | undefined) => void;
  setHistoryCursor: (cursor: string | undefined) => void;
}) => {
  const client = useQueryClient();
  const [runStarting, setRunStarting] = useState(false);
  const [startedRun, setStartedRun] = useState<AutomationRun | null>(null);
  const [runError, setRunError] = useState<Error | null>(null);
  const [toggling, setToggling] = useState(false);
  const [toggleError, setToggleError] = useState<Error | null>(null);
  const [conflictNotice, setConflictNotice] = useState<string | null>(null);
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

  /** Enable or disable through a full replacement: the API takes the whole
      definition plus the revision this change was based on. A stale revision is
      reported and the current definition is refetched rather than overwritten. */
  const setEnabled = async (enabled: boolean) => {
    // A definition reported absent (404) is not a baseline to mutate from, and
    // a request already in flight owns the switch until it settles.
    if (!automation || toggling) {
      return;
    }
    const current = automation;
    setToggling(true);
    setToggleError(null);
    setConflictNotice(null);
    let failure: Error | null = null;
    try {
      const updated = await replaceEnablement(current, enabled);
      await reconcileAutomation(client, baseVersion, updated);
    } catch (error_) {
      failure = error_ instanceof Error ? error_ : new Error(String(error_));
    }
    if (!active.current) {
      return;
    }
    if (failure && problemCode(failure) === "revision_conflict") {
      setConflictNotice(
        "Revision conflict (409 revision_conflict): another writer replaced this Automation, so " +
          "enablement was not changed."
      );
      await refresh();
      if (!active.current) {
        return;
      }
    } else if (failure) {
      setToggleError(
        failure instanceof ApiError
          ? failure
          : new Error(
              "Hearth couldn't confirm the enablement change. Refresh to check the current definition before trying again."
            )
      );
    }
    setToggling(false);
  };

  return {
    conflictNotice,
    refreshDefinition: async () => {
      if ((await refresh()) && active.current) {
        setToggleError(null);
      }
    },
    runError,
    runNow,
    runStarting,
    setEnabled,
    startedRun,
    toggleError,
    toggling,
  };
};
