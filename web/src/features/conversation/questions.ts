import { z } from "zod";

import type { Activity, ConversationItem } from "./runtime";

export const ASK_USER = "ask_user";

const questionSchema = z.object({
  question: z.string().min(1),
  options: z
    .array(
      z.object({
        id: z.string().min(1),
        label: z.string().min(1),
        // Core reads a null optional field as missing; so does the card.
        description: z.string().nullish(),
      })
    )
    .min(2),
  multiple: z.boolean().nullish(),
});
export type Question = z.infer<typeof questionSchema>;

/**
 * - open: the latest reply asked it and nothing has answered it yet.
 * - sending: the person picked; their answer is on its way.
 * - answered: a later message picked from it.
 * - passed: a later message replied without picking.
 */
export type QuestionState = "open" | "sending" | "answered" | "passed";

export interface QuestionPresentation {
  callId: string;
  question: Question;
  state: QuestionState;
  /** The exact message shown in this card; call IDs can recur across turns. */
  answerMessageId?: string;
  /** The picked option ids, for sending and answered Questions. */
  selected: string[];
}

/** Core sends the model this exact text when it shows a Question. */
const shownResult = "Question shown.";

/** A Question the person saw: Core accepted the call and showed it. */
export const shownQuestion = (call: Activity): Question | null => {
  if (call.name !== ASK_USER || !call.result?.startsWith(shownResult)) {
    return null;
  }
  try {
    const parsed = questionSchema.safeParse(JSON.parse(call.arguments));
    return parsed.success ? parsed.data : null;
  } catch {
    return null;
  }
};

/**
 * Each shown Question's state, keyed by activity key. The first user message
 * after a Question decides it: a pick for this call answers it, anything else
 * passes it over.
 */
export const questionStates = (
  items: ConversationItem[]
): Map<string, QuestionPresentation> => {
  const states = new Map<string, QuestionPresentation>();
  for (const [index, item] of items.entries()) {
    if (item.role !== "assistant") {
      continue;
    }
    const next = items.slice(index + 1).find((later) => later.role === "user");
    for (const call of item.activities) {
      const question = shownQuestion(call);
      if (!question) {
        continue;
      }
      const card = { callId: call.id, question };
      if (next?.answer?.call_id === call.id) {
        states.set(call.key, {
          ...card,
          state: next.pending ? "sending" : "answered",
          selected: next.answer.selected,
          answerMessageId: next.id,
        });
      } else {
        states.set(call.key, {
          ...card,
          state: next ? "passed" : "open",
          selected: [],
        });
      }
    }
  }
  return states;
};

/** The text a pick sends: the chosen labels, in the order offered. */
export const answerText = (question: Question, selected: string[]) =>
  question.options
    .filter((option) => selected.includes(option.id))
    .map((option) => option.label)
    .join(", ");
