import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";

import type { AutomationDocument } from "../document";

interface History {
  past: AutomationDocument[];
  present: AutomationDocument;
  future: AutomationDocument[];
}

/**
 * Apply an edit to the current document. The edit throws when its result is
 * invalid; `commit` then keeps the document, records why, and returns false.
 * Return undefined for a locally held draft to preserve the current error.
 * Returning the current document is a successful no-op and clears the error.
 */
export type Commit = (
  update: (current: AutomationDocument) => AutomationDocument | undefined
) => boolean;

/**
 * The edited document with undo and redo. Each new present, including one
 * from undo or redo, reaches `onChange`.
 */
export const useFlowHistory = (
  initial: AutomationDocument,
  onChange: ((document: AutomationDocument) => void) | undefined,
  /** Refuses every edit, undo and redo included, as while a save is in flight. */
  frozen = false,
  suggestionPast?: AutomationDocument[]
) => {
  const [history, setHistory] = useState<History>({
    past: suggestionPast ?? [],
    present: initial,
    future: [],
  });
  const [error, setError] = useState<string | null>(null);
  // Counts undo and redo, so a panel holding unapplied text can start fresh.
  const [jumps, setJumps] = useState(0);
  // The latest present, so two edits in one tick each build on the one before.
  const present = useRef(initial);

  const frozenNow = useRef(frozen);
  useEffect(() => {
    frozenNow.current = frozen;
  }, [frozen]);

  const reported = useRef(initial);
  const received = useRef(initial.source);
  // A stream can deliver several suggestions before React renders, even
  // before the editor mounts. Each intermediate document is one undo step.
  const previousPast = useRef(suggestionPast);
  useLayoutEffect(() => {
    const offset = previousPast.current?.length ?? 0;
    previousPast.current = suggestionPast;
    const additions = suggestionPast?.slice(offset);
    if (!additions?.length && initial.source === received.current) {
      return;
    }
    received.current = initial.source;
    if (!additions?.length && initial.source === present.current.source) {
      return;
    }
    present.current = initial;
    reported.current = initial;
    setJumps((count) => count + 1);
    setError(null);
    setHistory((current) => ({
      past: [
        ...current.past,
        ...(additions?.length ? additions : [current.present]),
      ],
      present: initial,
      future: [],
    }));
  }, [initial, suggestionPast]);
  useEffect(() => {
    if (
      history.present === present.current &&
      history.present !== reported.current
    ) {
      reported.current = history.present;
      onChange?.(history.present);
    }
  }, [history.present, onChange]);

  const commit = useCallback<Commit>((update) => {
    if (frozenNow.current) {
      return false;
    }
    try {
      const base = present.current;
      const next = update(base);
      if (next === undefined) {
        return false;
      }
      if (next !== base) {
        present.current = next;
        setHistory((current) => ({
          past: [...current.past, current.present],
          present: next,
          future: [],
        }));
      }
      setError(null);
      return true;
    } catch (error_) {
      setError(error_ instanceof Error ? error_.message : String(error_));
      return false;
    }
  }, []);

  const step = useCallback((back: boolean) => {
    if (frozenNow.current) {
      return;
    }
    setError(null);
    setJumps((count) => count + 1);
    setHistory((current) => {
      if (back) {
        const previous = current.past.at(-1);
        if (!previous) {
          return current;
        }
        present.current = previous;
        return {
          past: current.past.slice(0, -1),
          present: previous,
          future: [current.present, ...current.future],
        };
      }
      const [next, ...rest] = current.future;
      if (!next) {
        return current;
      }
      present.current = next;
      return {
        past: [...current.past, current.present],
        present: next,
        future: rest,
      };
    });
  }, []);

  return {
    document: history.present,
    commit,
    undo: useCallback(() => step(true), [step]),
    redo: useCallback(() => step(false), [step]),
    edits: history.past.length,
    jumps,
    canRedo: history.future.length > 0,
    error,
    handleDismissError: () => setError(null),
  };
};

export type FlowHistory = ReturnType<typeof useFlowHistory>;
