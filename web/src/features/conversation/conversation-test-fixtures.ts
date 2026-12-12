import type { AgentMessage, TurnState } from "../../api/agent";

// Core exposes only running and failed turns alongside the stored messages.
export const runningTurn = {
  state: "running",
  started_at: "2026-11-09T10:00:30Z",
} as const satisfies TurnState;

export const failedTurn = (prompt: string) =>
  ({
    ...runningTurn,
    state: "failed",
    error: "agent turn failed",
    prompt,
  }) as const satisfies TurnState;

export const completedMessages = (
  prompt: string,
  reply: string,
  firstId = 1
): AgentMessage[] => [
  {
    message_id: firstId,
    role: "user",
    content: prompt,
    created_at: runningTurn.started_at,
  },
  {
    message_id: firstId + 1,
    role: "assistant",
    content: reply,
    created_at: runningTurn.started_at,
  },
];
