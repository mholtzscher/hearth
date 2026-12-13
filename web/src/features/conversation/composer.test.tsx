import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { createAgent } from "@ui-sdk/react/agent";
import { createRef } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { ConversationComposer } from "./composer";

const setup = () => {
  const onSend = vi
    .fn<(text: string) => Promise<void>>()
    .mockResolvedValue(undefined);
  render(
    <ConversationComposer
      prompt={createRef<HTMLTextAreaElement>()}
      busy={false}
      loading={false}
      failedPrompt=""
      saving={false}
      editorValid
      sendBlocked={false}
      automationName={undefined}
      viewTitle={undefined}
      onShow={vi.fn<() => void>()}
      onCloseDraft={vi.fn<() => void>()}
      onSend={onSend}
    />
  );
  return { onSend, input: screen.getByRole("textbox", { name: "Ask Hearth" }) };
};

describe(ConversationComposer, () => {
  afterEach(cleanup);

  it("lets an agent fill and send a multiline prompt by name", async () => {
    const { onSend, input } = setup();
    const agent = createAgent();
    const labels = agent.snapshot().map(({ label }) => label);
    expect(labels).toContain("Ask Hearth");
    expect(labels).toContain("Send message");
    const text = "Compare temperatures:\nKitchen and Hall";
    const result = await agent.act({
      steps: [
        { ref: "Ask Hearth", action: "setValue", args: [text] },
        { ref: "Send message", action: "press" },
      ],
    });
    expect(result.ok).toBeTruthy();
    expect(onSend).toHaveBeenCalledExactlyOnceWith(text);
    expect(input).toHaveProperty("value", "");
  });

  it("does not send when Enter confirms an IME composition", () => {
    const { onSend, input } = setup();
    fireEvent.input(input, { target: { value: "台所" } });
    fireEvent.compositionStart(input);
    fireEvent.keyDown(input, { key: "Enter", isComposing: true });
    fireEvent.compositionEnd(input, { data: "台所" });
    expect(onSend).not.toHaveBeenCalled();
    expect(input).toHaveProperty("value", "台所");
  });
});
