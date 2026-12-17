// @vitest-environment node
import { describe, expect, it } from "vitest";

import { answerText, questionStates, shownQuestion } from "./questions";
import type { Activity, ConversationItem } from "./runtime";

const shown =
  "Question shown. End your reply; the person's answer arrives as their next message.";
const question = {
  question: "Which lights?",
  options: [
    { id: "lamps", label: "Lamps only" },
    { id: "all", label: "All lights" },
  ],
};
const ask = (overrides: Partial<Activity> = {}): Activity => ({
  key: "row-2:ask-1",
  id: "ask-1",
  name: "ask_user",
  arguments: JSON.stringify(question),
  result: shown,
  ...overrides,
});
const reply = (activities: Activity[]): ConversationItem => ({
  id: "row-2",
  role: "assistant",
  text: "",
  activities,
  artifacts: [],
});
const user = (
  id: string,
  extra: Partial<ConversationItem> = {}
): ConversationItem => ({
  id,
  role: "user",
  text: "Lamps only",
  activities: [],
  artifacts: [],
  ...extra,
});

describe(shownQuestion, () => {
  it("reads a Question Core showed", () => {
    expect(shownQuestion(ask())).toStrictEqual(question);
  });

  it("reads null optional fields as missing, as Core does", () => {
    const withNulls = {
      question: "Which lights?",
      multiple: null,
      options: [
        { id: "lamps", label: "Lamps only", description: null },
        { id: "all", label: "All lights" },
      ],
    };
    expect(
      shownQuestion(ask({ arguments: JSON.stringify(withNulls) }))
    ).toMatchObject({ question: "Which lights?", multiple: null });
  });

  it.each([
    ["another tool", { name: "list_devices" }],
    ["a pending call", { result: undefined }],
    ["a rejected call", { result: "error: invalid ask_user arguments" }],
    ["unreadable arguments", { arguments: "{" }],
    ["arguments of another shape", { arguments: '{"question":"Q"}' }],
  ])("ignores %s", (_, overrides) => {
    expect(shownQuestion(ask(overrides))).toBeNull();
  });
});

const stateOf = (items: ConversationItem[]) =>
  questionStates(items).get("row-2:ask-1");

describe(questionStates, () => {
  it("keeps the latest Question open", () => {
    expect(stateOf([user("row-1"), reply([ask()])])).toMatchObject({
      callId: "ask-1",
      state: "open",
      selected: [],
    });
  });

  it("marks a pick that is still sending", () => {
    const answer = { call_id: "ask-1", selected: ["lamps"] };
    expect(
      stateOf([
        reply([ask()]),
        user("pending-user-1", { answer, pending: true }),
      ])
    ).toMatchObject({ state: "sending", selected: ["lamps"] });
  });

  it("marks a stored pick answered", () => {
    const answer = { call_id: "ask-1", selected: ["all"] };
    expect(stateOf([reply([ask()]), user("row-4", { answer })])).toMatchObject({
      state: "answered",
      selected: ["all"],
    });
  });

  it("passes over a Question the next message did not pick from", () => {
    expect(
      stateOf([
        reply([ask()]),
        user("row-4"),
        user("row-6", { answer: { call_id: "ask-1", selected: ["all"] } }),
      ])
    ).toMatchObject({ state: "passed", selected: [] });
  });

  it("leaves other tool calls out", () => {
    const states = questionStates([
      reply([
        ask({ key: "list", id: "list", name: "list_devices" }),
        ask({ result: "error: invalid" }),
      ]),
    ]);
    expect(states.size).toBe(0);
  });
});

describe(answerText, () => {
  it("joins picked labels in the order offered", () => {
    expect(answerText(question, ["all", "lamps"])).toBe(
      "Lamps only, All lights"
    );
  });
});
