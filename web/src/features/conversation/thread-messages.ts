import { pendingArtifactCalls } from "./runtime";
import type { ConversationItem, LiveTurn } from "./runtime";

export const conversationItems = ({
  items,
  optimistic,
  live,
  queued,
}: {
  items: ConversationItem[];
  optimistic: ConversationItem | null;
  live: LiveTurn | null;
  queued: ConversationItem | null;
}): ConversationItem[] => [
  ...items,
  ...(optimistic ? [{ ...optimistic, pending: !live?.started }] : []),
  ...(live
    ? [
        {
          id: "live",
          role: "assistant" as const,
          text: live.reply,
          activities: live.activities,
          artifacts: live.artifacts,
          pendingArtifacts: pendingArtifactCalls(live),
        },
      ]
    : []),
  ...(queued ? [queued] : []),
];

export const sendIsBlocked = ({
  busy,
  loading,
  needsRecovery,
  saving,
  editorValid,
}: {
  busy: boolean;
  loading: boolean;
  needsRecovery: boolean;
  saving: boolean;
  editorValid: boolean;
}) => busy || loading || needsRecovery || saving || !editorValid;
