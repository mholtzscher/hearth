import type { ThreadSuggestion } from "@assistant-ui/react";
import { useCallback, useEffect, useRef, useState } from "react";

/** Shown when Core has no generated starter questions or cannot be read. */
export const FALLBACK_STARTER_QUESTIONS: readonly ThreadSuggestion[] = [
  {
    title: "Show me the temperatures",
    prompt: "Show me the temperatures throughout the house.",
  },
  {
    title: "Which devices are unavailable?",
    prompt: "Which devices are unavailable right now?",
  },
  {
    title: "Chart light brightness today",
    prompt: "Show light brightness over the past day.",
  },
];

interface StarterQuestionSelectionInput {
  /** Core generation that served these questions. */
  version: number;
  /** The thread has no stored, optimistic, live, or queued item. */
  empty: boolean;
  /** Conversation history is still loading. */
  loading: boolean;
  /** Core's generated questions, or null before they load or when the read fails. */
  served: readonly ThreadSuggestion[] | null;
  /** The first read of Core's questions has not answered yet. */
  pending: boolean;
  /** Core generates questions, so they can be regenerated on request. */
  enabled: boolean;
  /** Reads Core's questions again, keeping the current ones on failure. */
  refresh: () => void;
  /** Asks Core to generate new questions now. */
  regenerate: () => Promise<readonly ThreadSuggestion[]>;
}

export interface StarterQuestionSelection {
  questions: readonly ThreadSuggestion[];
  /** Offer "Suggest other questions": questions are showing and Core generates them. */
  canRegenerate: boolean;
  regenerating: boolean;
  /** The last request for new questions failed; the shown questions remain. */
  regenerateFailed: boolean;
  regenerate: () => Promise<void>;
}

const NO_STARTER_QUESTIONS: readonly ThreadSuggestion[] = [];

interface Selection {
  version: number;
  questions: readonly ThreadSuggestion[];
  status: "idle" | "regenerating" | "failed";
}

/**
 * Picks the starter questions when the empty state first appears and keeps
 * them until it closes or Core changes, so a refresh never moves a chip. Generated
 * questions win when there are any. Until the first read of Core's questions
 * answers, no chips are offered, because the choice cannot change once shown.
 * Closing the empty state reads Core again, so the next empty conversation
 * sees newer questions. Asking for other questions replaces the shown ones
 * only when Core returns some, and only while the empty state is still open.
 */
export const useStarterQuestionSelection = ({
  version,
  empty,
  loading,
  served,
  pending,
  enabled,
  refresh,
  regenerate,
}: StarterQuestionSelectionInput): StarterQuestionSelection => {
  const open = empty && !loading && !pending;
  const [selection, setSelection] = useState<Selection | null>(null);
  if (open && selection?.version !== version) {
    setSelection({
      version,
      questions: served?.length ? served : FALLBACK_STARTER_QUESTIONS,
      status: "idle",
    });
  } else if (selection && (!empty || selection.version !== version)) {
    setSelection(null);
  }
  const shown = useRef<number | null>(null);
  useEffect(() => {
    if (open) {
      shown.current = version;
    } else if (!empty && shown.current === version) {
      shown.current = null;
      refresh();
    }
  }, [open, empty, refresh, version]);
  const requestOther = useCallback(async () => {
    if (!selection) {
      return;
    }
    // Only the selection that started this request can accept its result.
    const request: Selection = { ...selection, status: "regenerating" };
    setSelection(request);
    try {
      const next = await regenerate();
      const questions = next.length ? next : selection.questions;
      setSelection((current) =>
        current === request ? { version, questions, status: "idle" } : current
      );
    } catch {
      setSelection((current) =>
        current === request ? { ...selection, status: "failed" } : current
      );
    }
  }, [regenerate, selection, version]);
  return {
    questions: selection?.questions ?? NO_STARTER_QUESTIONS,
    canRegenerate: enabled && selection !== null,
    regenerating: selection?.status === "regenerating",
    regenerateFailed: selection?.status === "failed",
    regenerate: requestOther,
  };
};
