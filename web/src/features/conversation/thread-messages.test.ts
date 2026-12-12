// @vitest-environment node
import { describe, expect, it } from "vitest";

import type { ConversationItem } from "./runtime";
import { convertMessage } from "./thread-messages";

const reply = (id: string): ConversationItem => ({
  id,
  role: "assistant",
  text: "",
  activities: [
    {
      id: "call",
      key: "call",
      name: "list_entities",
      arguments: "{}",
      result: undefined,
    },
  ],
  artifacts: [],
});

describe(convertMessage, () => {
  it("shows the followed reply as running while its turn runs", () => {
    expect(convertMessage(reply("7"), "m7", true, "7").status).toStrictEqual({
      type: "running",
    });
  });

  it("shows the same reply as incomplete once nothing follows it", () => {
    expect(convertMessage(reply("7"), "m7", false, "7").status).toStrictEqual({
      type: "incomplete",
      reason: "other",
    });
    expect(convertMessage(reply("6"), "m6", true, "7").status).toStrictEqual({
      type: "incomplete",
      reason: "other",
    });
  });

  it("renders a shown Question as its own part, not tool activity", () => {
    const item: ConversationItem = {
      ...reply("8"),
      activities: [
        ...reply("8").activities,
        {
          id: "ask-1",
          key: "ask",
          name: "ask_user",
          arguments: "{}",
          result: "Question shown.",
        },
      ],
    };
    const presentation = {
      callId: "ask-1",
      question: {
        question: "Which?",
        options: [
          { id: "a", label: "A" },
          { id: "b", label: "B" },
        ],
      },
      state: "open" as const,
      selected: [],
    };
    const { content } = convertMessage(
      item,
      "m8",
      false,
      undefined,
      new Map([["ask", presentation]])
    );
    expect(content).toStrictEqual([
      expect.objectContaining({ type: "tool-call", toolName: "list_entities" }),
      { type: "data-hearth-question", id: "question:ask", data: presentation },
    ]);
  });
});
