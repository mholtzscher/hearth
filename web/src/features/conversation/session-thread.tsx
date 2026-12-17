import { useMemo, useState } from "react";
import type { RefObject } from "react";

import type { QuestionAnswer } from "../../api/agent";
import { useWorkspace } from "../workspace/workspace";
import type { ConversationSession } from "./conversation-session";
import { ConversationThread } from "./conversation-thread";
import { useConversations } from "./conversations-provider";
import type { useConversationSession } from "./conversations-provider";
import { QuestionAnswers } from "./question-card";
import { questionStates } from "./questions";
import { groupReplies } from "./runtime";
import type { PresentedArtifact } from "./runtime";
import { useStarterQuestionSelection } from "./starter-questions";
import { conversationItems, sendIsBlocked } from "./thread-messages";
import { useTurnMessageIds } from "./turn-ids";

// Home can reuse a registry key. Creation changes the URL but keeps the same session.
const useThreadKey = (session: ConversationSession) => {
  const [thread, setThread] = useState({ session, generation: 0 });
  if (thread.session !== session) {
    setThread({ session, generation: thread.generation + 1 });
  }
  return String(thread.generation);
};

export const SessionThread = ({
  conversation,
  send,
  prompt,
  select,
  visible,
  hidden = false,
  canvasOpen = false,
  showCanvas,
  closeCanvas,
  docked = false,
  placeholder,
}: {
  conversation: ReturnType<typeof useConversationSession>;
  send: (text: string, answer?: QuestionAnswer) => Promise<void>;
  prompt: RefObject<HTMLTextAreaElement | null>;
  select: (item: PresentedArtifact) => void;
  visible: boolean;
  hidden?: boolean;
  canvasOpen?: boolean;
  showCanvas: () => void;
  closeCanvas: () => void;
  docked?: boolean;
  placeholder?: string;
}) => {
  const workspace = useWorkspace();
  const {
    session,
    items,
    busy,
    loading,
    error,
    live,
    optimistic,
    failedPrompt,
    needsRecovery,
    queued,
    following,
  } = conversation;
  const allItems = useMemo(
    () => conversationItems({ items, optimistic, live, queued }),
    [items, optimistic, live, queued]
  );
  const replies = useMemo(() => groupReplies(allItems), [allItems]);
  const questions = useMemo(() => questionStates(replies), [replies]);
  const {
    version,
    linkedAutomationId,
    starterQuestions,
    starterQuestionsEnabled,
    starterQuestionsPending,
    refreshStarterQuestions,
    regenerateStarterQuestions,
  } = useConversations();
  const starters = useStarterQuestionSelection({
    version,
    empty: !docked && allItems.length === 0,
    loading,
    served: starterQuestions,
    pending: starterQuestionsPending,
    enabled: starterQuestionsEnabled,
    refresh: refreshStarterQuestions,
    regenerate: regenerateStarterQuestions,
  });
  const lastReply = replies.at(-1);
  const followedId =
    following && lastReply?.role === "assistant" ? lastReply.id : undefined;
  const threadKey = useThreadKey(session);
  const messageId = useTurnMessageIds(threadKey, replies, optimistic?.id);
  const sendBlocked = sendIsBlocked({
    busy,
    loading,
    needsRecovery,
    saving: workspace.saving,
    editorValid: workspace.editorValid,
  });
  const questionActions = {
    answer: (callId: string, text: string, selected: string[]) => {
      send(text, { call_id: callId, selected });
    },
    disabled: sendBlocked,
  };
  return (
    <QuestionAnswers value={questionActions}>
      <ConversationThread
        state={{
          loading,
          empty: !docked && allItems.length === 0,
          busy,
          error,
          // Only restore a prompt that still belongs to the visible session.
          failedPrompt:
            session.getSnapshot().failedPrompt === failedPrompt
              ? failedPrompt
              : "",
          needsRecovery,
          queued,
          saving: workspace.saving,
          editorValid: workspace.editorValid,
        }}
        actions={{
          onSendQueued: () => session.sendQueued(),
          onDiscardFailed: () => session.discardFailedPrompt(),
          onCancelQueued: () => session.cancelQueued(),
          onRetryHistory: () => session.load(),
        }}
        display={{
          docked,
          linkedAutomationId: (artifact) =>
            linkedAutomationId(conversation.id, artifact),
          select,
          openId:
            (docked ? workspace.automationDraft : workspace.draft)
              ?.origin_artifact_id ?? null,
          visible,
          threadKey,
          replies,
          questions,
          messageId,
          followedId,
          canvasOpen,
          hidden,
        }}
        starters={{
          questions: starters.questions,
          canRegenerate: starters.canRegenerate,
          regenerating: starters.regenerating,
          regenerateFailed: starters.regenerateFailed,
          onRegenerate: starters.regenerate,
        }}
        composer={{
          prompt,
          placeholder,
          onSend: send,
          sendBlocked,
          viewTitle: docked ? undefined : workspace.context?.definition.title,
          onShow: showCanvas,
          onCloseDraft: closeCanvas,
        }}
      />
    </QuestionAnswers>
  );
};
