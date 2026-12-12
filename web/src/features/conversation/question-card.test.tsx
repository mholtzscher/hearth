import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { createAgent } from "@ui-sdk/react/agent";
import { afterEach, describe, expect, it, vi } from "vitest";

import { QuestionAnswers, QuestionCard } from "./question-card";

const agent = createAgent();

const renderQuestion = (multiple: boolean) => {
  const answer = vi.fn<(id: string, text: string, picks: string[]) => void>();
  const question = multiple ? "Which rooms?" : "Which room?";
  render(
    <QuestionAnswers value={{ answer, disabled: false }}>
      <QuestionCard
        type="data"
        name="hearth-question"
        status={{ type: "complete" }}
        data={{
          callId: "ask-1",
          state: "open",
          selected: [],
          question: {
            question,
            multiple,
            options: [
              { id: "living", label: "Living room" },
              { id: "hall", label: "Hallway" },
            ],
          },
        }}
      />
    </QuestionAnswers>
  );
  const components = agent
    .snapshot()
    .filter((entry) => !entry.offPage && entry.component !== "more");
  for (const entry of components) {
    expect(entry.label).toBeTruthy();
  }
  const control = components.find((entry) => entry.label === question);
  return { answer, control, question };
};

describe(QuestionCard, () => {
  afterEach(cleanup);

  it("sends the option pressed through the question toolbar", async () => {
    const { answer, control, question } = renderQuestion(false);
    const buttons = control?.buttons;
    expect(buttons).toStrictEqual(["Living room", "Hallway"]);

    const result = await agent.act({
      steps: [{ ref: question, action: "press", args: [buttons?.[1]] }],
    });
    expect(result.ok).toBeTruthy();
    expect(answer).toHaveBeenCalledExactlyOnceWith("ask-1", "Hallway", [
      "hall",
    ]);
  });

  it("collects agent selections until Send is pressed", async () => {
    const { answer, control } = renderQuestion(true);
    expect(control).toMatchObject({ multiple: true, value: [] });

    const result = await agent.act({
      steps: [
        { ref: "Living room", action: "setPressed", args: [true] },
        { ref: "Hallway", action: "setPressed", args: [true] },
      ],
    });
    expect(result.ok).toBeTruthy();
    expect(screen.getByText("2 selected")).toBeTruthy();
    expect(answer).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    expect(answer).toHaveBeenCalledExactlyOnceWith(
      "ask-1",
      "Living room, Hallway",
      ["living", "hall"]
    );
  });
});
