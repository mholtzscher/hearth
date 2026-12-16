import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, waitFor, within } from "storybook/test";

import { createApplicationHandlers } from "../../../.storybook/application-fixtures";
import { FixtureConversationThread } from "../../../.storybook/conversation";
import { createFixtureConversation } from "../../../.storybook/fixture-conversation";
import type { FixtureSeed } from "../../../.storybook/fixture-conversation";
import { fixtureNow } from "../../../.storybook/fixtures";
import {
  expectNoHorizontalOverflow,
  watchHeight,
} from "../../../.storybook/play";
import type { AgentMessage } from "../../api/agent";
import { ConversationThread } from "./conversation-thread";

const single = {
  question: "Which living room lights should I dim for the movie?",
  options: [
    {
      id: "lamps",
      label: "Lamps only",
      description: "Floor lamp and reading lamp",
    },
    {
      id: "all",
      label: "All lights",
      description: "Includes the ceiling light",
    },
    { id: "ceiling", label: "Ceiling light only" },
  ],
};
const multiple = {
  question: "Which rooms should the evening scene include?",
  multiple: true,
  options: [
    { id: "living", label: "Living room" },
    { id: "kitchen", label: "Kitchen" },
    { id: "hall", label: "Hallway" },
  ],
};

/** A conversation whose last reply asked a Question; later rows decide it. */
const askedHistory = (
  question: object,
  later: AgentMessage[] = [],
  result = "Question shown. End your reply; the person's answer arrives as their next message."
): AgentMessage[] => [
  {
    message_id: 1,
    role: "user",
    content: "Dim the lights for a movie.",
    created_at: fixtureNow,
  },
  {
    message_id: 2,
    role: "assistant",
    content: "",
    tool_calls: ["ask_user"],
    calls: [
      { id: "ask-1", name: "ask_user", arguments: JSON.stringify(question) },
    ],
    created_at: fixtureNow,
  },
  {
    message_id: 3,
    role: "tool",
    content: result,
    tool_call_id: "ask-1",
    tool_name: "ask_user",
    created_at: fixtureNow,
  },
  ...later,
];

const reply = (id: number, content: string): AgentMessage => ({
  message_id: id,
  role: "assistant",
  content,
  created_at: fixtureNow,
});

const meta = {
  title: "Components/QuestionCard",
  component: ConversationThread,
  tags: ["ai-generated"],
  args: {
    state: {
      loading: false,
      empty: false,
      busy: false,
      error: "",
      failedPrompt: "",
      needsRecovery: false,
      queued: null,
      saving: false,
      editorValid: true,
    },
    actions: {
      onSendQueued: fn(),
      onDiscardFailed: fn(),
      onCancelQueued: fn(),
      onRetryHistory: fn(),
    },
    display: {
      select: fn(),
      openId: null,
      visible: true,
      threadKey: "story-conversation",
      replies: [],
      questions: new Map(),
      messageId: fn(),
      canvasOpen: false,
      hidden: false,
    },
    composer: {
      prompt: { current: null },
      onSend: fn(),
      sendBlocked: false,
      automationName: undefined,
      viewTitle: undefined,
      onShow: fn(),
      onCloseDraft: fn(),
    },
  },
  argTypes: { composer: { control: false } },
  decorators: [
    (Story) => (
      <div className="flex h-[720px] flex-col">
        <Story />
      </div>
    ),
  ],
  parameters: {
    docs: {
      description: {
        component:
          "A Question the agent asked with `ask_user`, inside the conversation thread. The person picks from its options, or replies in their own words through the composer. While a pick sends, every option stays in place with the pick marked, so pressing never moves the card. Once decided, the card folds to its question and outcome; its options open on request.",
      },
    },
  },
  loaders: [
    ({ parameters }) => ({
      conversation: createFixtureConversation(
        parameters.conversation as FixtureSeed
      ),
    }),
  ],
  beforeEach({ msw }) {
    msw.use(...createApplicationHandlers());
  },
  render: (args, { loaded }) => (
    <FixtureConversationThread conversation={loaded.conversation} {...args} />
  ),
} satisfies Meta<typeof ConversationThread>;
export default meta;
type Story = StoryObj<typeof meta>;

const findCard = async (canvasElement: HTMLElement) => {
  const card = canvasElement.querySelector<HTMLElement>(
    "[data-slot=question-card]"
  );
  await expect(card).not.toBeNull();
  return card as HTMLElement;
};

const expectNoAnswerBubble = async (
  canvasElement: HTMLElement,
  text: string
) => {
  const outsideCard = within(canvasElement)
    .queryAllByText(text)
    .filter((element) => !element.closest("[data-slot=question-card]"));
  await expect(outsideCard).toHaveLength(0);
};

export const PickOne: Story = {
  parameters: { conversation: { history: askedHistory(single) } },
  play: async ({ canvasElement, userEvent, loaded }) => {
    const card = await findCard(canvasElement);
    const scope = within(card);
    await expect(
      scope.getByRole("heading", { name: single.question })
    ).toBeVisible();
    await expect(
      scope.getByText("Or type your own answer below.")
    ).toBeVisible();
    const lamps = scope.getByRole("button", { name: /Lamps only/u });
    await expect(lamps).not.toHaveAttribute("aria-pressed");
    await expect(lamps).toHaveAccessibleName(
      "Lamps only Floor lamp and reading lamp"
    );
    lamps.focus();
    await userEvent.keyboard("{ArrowDown}");
    await expect(
      scope.getByRole("button", { name: /All lights/u })
    ).toHaveFocus();
    await userEvent.keyboard("{End}");
    await expect(
      scope.getByRole("button", { name: /Ceiling light only/u })
    ).toHaveFocus();
    await watchHeight(card, async () => {
      await userEvent.keyboard("{ArrowDown}");
      await expect(lamps).toHaveFocus();
      await userEvent.keyboard("{ArrowUp}{Home}");
      await expect(lamps).toHaveFocus();
      await expect(card).toHaveAttribute("data-state", "open");
      await userEvent.keyboard("{Enter}");
      await expect(card).toHaveAttribute("data-state", "sending");
    });
    await expect(scope.queryByRole("button")).toBeNull();
    await expect(scope.getByText("Sending your answer…")).toBeVisible();
    const chosen = card.querySelector("[data-chosen]");
    await expect(chosen).toHaveTextContent("Lamps only");
    await expect(chosen).toHaveTextContent("(your answer)");

    await expectNoAnswerBubble(canvasElement, "Lamps only");
    loaded.conversation.apply([{ type: "turn.started" }]);
    await waitFor(() =>
      expect(
        canvasElement.querySelector("[data-slot=question-card]")
      ).toHaveAttribute("data-state", "answered")
    );
    await expectNoAnswerBubble(canvasElement, "Lamps only");
    const folded = within(await findCard(canvasElement));
    await expect(
      folded.getByRole("button", { name: /Lamps only/u })
    ).toHaveAttribute("aria-expanded", "false");
  },
};

export const PickSeveral: Story = {
  parameters: { conversation: { history: askedHistory(multiple) } },
  play: async ({ canvasElement, userEvent, loaded }) => {
    const card = await findCard(canvasElement);
    const scope = within(card);
    const send = scope.getByRole("button", { name: "Send" });
    await expect(send).toBeDisabled();
    await watchHeight(card, async () => {
      const group = within(
        scope.getByRole("group", { name: multiple.question })
      );
      const living = group.getByRole("button", { name: "Living room" });
      const hall = group.getByRole("button", { name: "Hallway" });
      living.focus();
      await userEvent.keyboard("{ArrowUp}");
      await expect(hall).toHaveFocus();
      await userEvent.keyboard("{ArrowDown}");
      await expect(living).toHaveFocus();
      await userEvent.keyboard("{End}");
      await expect(hall).toHaveFocus();
      await expect(send).toBeDisabled();
      await userEvent.keyboard(" ");
      await expect(hall).toHaveAttribute("aria-pressed", "true");
      await userEvent.keyboard("{Home}");
      await expect(living).toHaveFocus();
      await expect(living).toHaveAttribute("aria-pressed", "false");
      await userEvent.keyboard("{Enter}");
      await expect(scope.getByText("2 selected")).toBeVisible();
      await userEvent.click(living);
      await expect(scope.getByText("1 selected")).toBeVisible();
      await userEvent.click(living);
      await userEvent.tab();
      await expect(send).toHaveFocus();
      await userEvent.keyboard("{Enter}");
      await expect(card).toHaveAttribute("data-state", "sending");
    });
    await expect(card.querySelectorAll("[data-chosen]")).toHaveLength(2);
    await expectNoAnswerBubble(canvasElement, "Living room, Hallway");
    loaded.conversation.apply([{ type: "turn.started" }]);
    await expect(
      await within(canvasElement).findByRole("button", {
        name: /Living room, Hallway/u,
      })
    ).toHaveAttribute("aria-expanded", "false");
    await expectNoAnswerBubble(canvasElement, "Living room, Hallway");
  },
};

export const SendBlocked: Story = {
  parameters: { conversation: { history: askedHistory(multiple), busy: true } },
  play: async ({ canvasElement }) => {
    const scope = within(await findCard(canvasElement));
    await Promise.all(
      multiple.options.map(({ label }) =>
        expect(scope.getByRole("button", { name: label })).toBeDisabled()
      )
    );
    await expect(scope.getByRole("button", { name: "Send" })).toBeDisabled();
  },
};

const pickedLamps: AgentMessage = {
  message_id: 4,
  role: "user",
  content: "Lamps only",
  answer: { call_id: "ask-1", selected: ["lamps"] },
  created_at: fixtureNow,
};

export const UnreadableQuestion: Story = {
  parameters: {
    conversation: {
      history: askedHistory({ question: single.question }, [pickedLamps]),
    },
  },
  play: async ({ canvasElement, canvas }) => {
    await expect(
      canvasElement.querySelector("[data-slot=question-card]")
    ).toBeNull();
    await expect(canvas.getByText("Lamps only")).toBeVisible();
  },
};

export const Answered: Story = {
  parameters: {
    conversation: {
      history: askedHistory(single, [
        pickedLamps,
        reply(5, "I dimmed the floor lamp and reading lamp to 30%."),
      ]),
    },
  },
  play: async ({ canvasElement, userEvent }) => {
    const card = await findCard(canvasElement);
    await expect(card).toHaveAttribute("data-state", "answered");
    await expectNoAnswerBubble(canvasElement, "Lamps only");
    // Folded: the question and the pick, no options.
    const trigger = within(card).getByRole("button");
    await expect(trigger).toHaveAttribute("aria-expanded", "false");
    await expect(
      card.querySelector("[data-slot=question-outcome]")
    ).toHaveTextContent("Lamps only");
    await expect(card.querySelector("[data-chosen]")).not.toBeVisible();
    await expect(within(card).getAllByRole("button")).toHaveLength(1);
    // The options open on request, with the pick marked.
    await userEvent.click(within(card).getByText(single.question));
    await expect(trigger).toHaveAttribute("aria-expanded", "true");
    await waitFor(() =>
      expect(card.querySelector("[data-chosen]")).toBeVisible()
    );
    await expect(card.querySelector("[data-chosen]")).toHaveTextContent(
      "Lamps only"
    );
  },
};

export const AnsweredInOwnWords: Story = {
  parameters: {
    conversation: {
      history: askedHistory(single, [
        {
          message_id: 4,
          role: "user",
          content: "Just the reading lamp",
          created_at: fixtureNow,
        },
        reply(5, "I dimmed the reading lamp to 30%."),
      ]),
    },
  },
  play: async ({ canvasElement }) => {
    const card = await findCard(canvasElement);
    await expect(card).toHaveAttribute("data-state", "passed");
    await expect(
      within(canvasElement).getByText("Just the reading lamp")
    ).toBeVisible();
    await expect(
      card.querySelector("[data-slot=question-outcome]")
    ).toHaveTextContent("Answered in your own words");
    await expect(card.querySelector("[data-chosen]")).toBeNull();
  },
};

/** A call Core rejected was never shown, so it stays ordinary tool activity. */
export const RejectedCall: Story = {
  parameters: {
    conversation: {
      history: askedHistory(
        { question: "Which?", options: [{ id: "a", label: "A" }] },
        [reply(4, "Which lights should I dim?")],
        "error: invalid ask_user arguments: options must list 2-6 answers. Fix them and call ask_user again."
      ),
    },
  },
  play: async ({ canvasElement, canvas }) => {
    await expect(
      canvasElement.querySelector("[data-slot=question-card]")
    ).toBeNull();
    await expect(await canvas.findByText("Used 1 tool")).toBeVisible();
  },
};

export const Phone: Story = {
  parameters: { conversation: { history: askedHistory(single) } },
  globals: { viewport: { value: "phone", isRotated: false } },
  play: async ({ canvasElement }) => {
    await findCard(canvasElement);
    await expectNoHorizontalOverflow(canvasElement);
  },
};
