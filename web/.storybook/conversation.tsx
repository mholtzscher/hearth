import type { ComponentProps } from "react";
import { useMemo, useRef, useSyncExternalStore } from "react";

import type { QuestionAnswer } from "../src/api/agent";
import { ConversationThread } from "../src/features/conversation/conversation-thread";
import { QuestionAnswers } from "../src/features/conversation/question-card";
import { questionStates } from "../src/features/conversation/questions";
import { groupReplies } from "../src/features/conversation/runtime";
import { FALLBACK_STARTER_QUESTIONS } from "../src/features/conversation/starter-questions";
import {
  conversationItems,
  sendIsBlocked,
} from "../src/features/conversation/thread-messages";
import { useTurnMessageIds } from "../src/features/conversation/turn-ids";
import type { FixtureConversation } from "./fixture-conversation";

/** Bind the fixture snapshot to the same thread props as AgentPage. */
export const FixtureConversationThread = ({
  conversation,
  state: args,
  display,
  composer,
  ...props
}: ComponentProps<typeof ConversationThread> & {
  conversation: FixtureConversation;
}) => {
  const prompt = useRef<HTMLTextAreaElement>(null);
  const state = useSyncExternalStore(
    conversation.subscribe,
    conversation.getSnapshot
  );
  const { key, items, optimistic, live, queued, busy, loading, needsRecovery } =
    state;
  const allItems = useMemo(
    () => conversationItems({ items, optimistic, live, queued }),
    [items, optimistic, live, queued]
  );
  const replies = useMemo(() => groupReplies(allItems), [allItems]);
  const questions = useMemo(() => questionStates(replies), [replies]);
  const messageId = useTurnMessageIds(key, replies, optimistic?.id);
  const sendBlocked = sendIsBlocked({
    busy,
    loading,
    needsRecovery,
    saving: args.saving,
    editorValid: args.editorValid,
  });
  const questionActions = {
    answer: (callId: string, text: string, selected: string[]) => {
      const answer: QuestionAnswer = { call_id: callId, selected };
      conversation.send(text, answer);
    },
    disabled: sendBlocked,
  };
  const onSend = (text: string) => {
    conversation.send(text);
    return Promise.resolve();
  };
  return (
    <QuestionAnswers value={questionActions}>
      <ConversationThread
        {...props}
        state={{
          ...args,
          empty: replies.length === 0,
          loading,
          busy,
          error: state.error,
          failedPrompt: state.failedPrompt,
          needsRecovery,
          queued,
        }}
        display={{ ...display, threadKey: key, replies, questions, messageId }}
        starters={
          props.starters ?? {
            questions: FALLBACK_STARTER_QUESTIONS,
            canRegenerate: false,
            regenerateFailed: false,
            regenerating: false,
            onRegenerate: () => Promise.resolve(),
          }
        }
        composer={{ ...composer, prompt, onSend, sendBlocked }}
      />
    </QuestionAnswers>
  );
};
