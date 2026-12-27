import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, waitFor, within } from "storybook/test";

import { animationNames } from "../../../.storybook/application";
import {
  conversationHistory,
  conversationPrompt,
  conversationReply,
  createApplicationHandlers,
  fixtureTurn,
  sentReply,
} from "../../../.storybook/application-fixtures";
import { FixtureConversationThread } from "../../../.storybook/conversation";
import { createFixtureConversation } from "../../../.storybook/fixture-conversation";
import type { FixtureConversation } from "../../../.storybook/fixture-conversation";
import { prefersReducedMotion } from "../../lib/motion";
import { ConversationThread } from "./conversation-thread";

const meta = {
  title: "Components/ConversationThread",
  component: ConversationThread,
  tags: ["ai-generated"],
  args: {
    state: {
      loading: false,
      empty: true,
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
      // FixtureConversationThread attaches its own ref.
      prompt: { current: null },
      onSend: fn(),
      sendBlocked: false,
      viewTitle: undefined,
      onShow: fn(),
      onCloseDraft: fn(),
    },
  },
  argTypes: { composer: { control: false } },
  decorators: [
    (Story) => (
      <div className="flex h-[640px] flex-col">
        <Story />
      </div>
    ),
  ],
  parameters: {
    docs: {
      description: {
        component:
          "The conversation log and composer, over a story-only fixture conversation (`.storybook/fixture-conversation.ts`) instead of a ConversationSession. Session state comes from `parameters.conversation`; a play function sends through the composer and applies the same turn events Core streams. Views and Automations still read synthetic Core HTTP.",
      },
    },
  },
  loaders: [
    ({ parameters }) => ({
      conversation: createFixtureConversation(parameters.conversation),
    }),
  ],
  beforeEach({ msw, parameters }) {
    msw.use(...createApplicationHandlers(parameters.applicationScenario));
  },
  render: (args, { loaded }) => (
    <FixtureConversationThread conversation={loaded.conversation} {...args} />
  ),
} satisfies Meta<typeof ConversationThread>;
export default meta;
type Story = StoryObj<typeof meta>;
type StoryContext = Parameters<NonNullable<Story["play"]>>[0];

const prompt = "What is the living room temperature?";
const loaded = { conversation: { history: conversationHistory() } };

/** Send through the composer, as the household does; the fixture starts the turn. */
const ask = async ({ canvas, userEvent }: StoryContext) => {
  const textbox = await canvas.findByRole("textbox", { name: "Ask Hearth" });
  await waitFor(() => expect(textbox).toBeEnabled());
  await userEvent.click(textbox);
  await userEvent.paste(prompt);
  await userEvent.click(canvas.getByRole("button", { name: "Send message" }));
};

const conversationOf = (context: StoryContext): FixtureConversation =>
  context.loaded.conversation;

/** Send, then apply the turn's opening events. */
const startTurn = async (
  context: StoryContext,
  turn: Parameters<typeof fixtureTurn>[0]
) => {
  await ask(context);
  const script = fixtureTurn(turn, [], { text: prompt });
  conversationOf(context).apply(script.events);
  return script;
};

const outcomeOf = (script: ReturnType<typeof fixtureTurn>) => {
  if (!script.outcome) {
    throw new Error("Expected a turn that completes");
  }
  return script.outcome;
};

export const LoadedConversation: Story = {
  parameters: loaded,
  play: async ({ args, canvas, userEvent }) => {
    // The reply fades in: found is not yet visible.
    await waitFor(async () =>
      expect(await canvas.findByText(conversationReply)).toBeVisible()
    );
    await userEvent.click(canvas.getByText("Used 1 tool", { exact: true }));
    await expect(canvas.getByText("compose_view · complete")).toBeVisible();
    const open = canvas.getByRole("button", { name: "Open in canvas" });
    await expect(open).toBeVisible();
    await expect(
      within(canvas.getByRole("log")).getByText(conversationPrompt)
    ).toBeVisible();
    await expect(
      await canvas.findByRole("switch", { name: "Hallway lamp power" })
    ).toHaveAttribute("aria-checked", "true");
    await userEvent.click(open);
    await expect(args.display.select).toHaveBeenCalledOnce();
  },
};

export const LegacyViewConversation: Story = {
  parameters: { conversation: { history: conversationHistory("legacy-view") } },
  play: async ({ canvas, userEvent }) => {
    // The reply fades in: found is not yet visible.
    await waitFor(async () =>
      expect(await canvas.findByText(conversationReply)).toBeVisible()
    );
    await userEvent.click(canvas.getByText("Used 1 tool", { exact: true }));
    await expect(canvas.getByText("present_view · complete")).toBeVisible();
    await expect(
      canvas.getByRole("button", { name: "Open in canvas" })
    ).toBeVisible();
  },
};

export const RichConversation: Story = {
  parameters: { conversation: { history: conversationHistory("rich") } },
  play: async ({ canvas, userEvent }) => {
    const log = within(await canvas.findByRole("log"));
    await expect(await log.findByText("Room readings")).toBeVisible();
    await expect(log.getByRole("table")).toBeVisible();
    await expect(log.getByText('{"temperature":21}')).toBeVisible();
    await expect(log.getByText("Kitchen: 21 °C")).toBeVisible();
    await expect(
      log.getByText(
        "This artifact cannot be shown in this Hearth version. The original tool result is retained."
      )
    ).toBeVisible();
    await userEvent.click(log.getByText("Original artifact"));
    await expect(log.getByText(/hearth.future/u)).toBeVisible();
  },
};

export const ReadingOlderMessages: Story = {
  parameters: { conversation: { history: conversationHistory("long") } },
  play: async ({ canvas }) => {
    await canvas.findByText(
      "Room 15 is comfortable. The temperature is 21.5 °C and the lamp is on."
    );
    const log = canvas.getByRole("log");
    await waitFor(() => expect(log.scrollTop).toBeGreaterThan(0));
    log.scrollTo({ top: 0, behavior: "instant" });
    const jump = await canvas.findByRole("button", { name: "Jump to latest" });
    await expect(jump).toBeVisible();
    await expect(getComputedStyle(jump).backgroundColor).toBe(
      "rgb(12, 12, 12)"
    );
  },
};

export const FollowingStream: Story = {
  parameters: { conversation: { history: conversationHistory("long") } },
  play: async (context) => {
    const { canvas, userEvent } = context;
    const log = canvas.getByRole("log");
    const distance = () => log.scrollHeight - log.scrollTop - log.clientHeight;
    const conversation = conversationOf(context);
    const script = fixtureTurn("view-ready", conversationHistory("long"), {
      text: prompt,
    });
    const outcome = outcomeOf(script);
    await ask(context);
    await waitFor(() => expect(distance()).toBeLessThanOrEqual(1));
    log.scrollTo({ top: 0, behavior: "instant" });
    const jump = await canvas.findByRole("button", { name: "Jump to latest" });
    conversation.apply(script.events);
    await canvas.findByRole("heading", { name: "Preparing a view" });
    await expect(log.scrollTop).toBe(0);
    await userEvent.click(jump);
    await waitFor(() => expect(distance()).toBeLessThanOrEqual(1));
    conversation.apply(outcome.results);
    const ready = await canvas.findByRole("heading", {
      name: "Morning overview",
    });
    await waitFor(() => expect(ready).toBeVisible());
    await waitFor(() => expect(distance()).toBeLessThanOrEqual(1));
    conversation.commit(outcome.history);
    await waitFor(() =>
      expect(
        canvas.queryByText("Looking through your home…")
      ).not.toBeInTheDocument()
    );
    await expect(ready).toBeInTheDocument();
    await waitFor(() => expect(distance()).toBeLessThanOrEqual(1));
  },
};

export const KeyboardSend: Story = {
  play: async (context) => {
    const { canvas, userEvent } = context;
    const input = canvas.getByRole("textbox", { name: "Ask Hearth" });
    await userEvent.type(input, "Check rooms:");
    await userEvent.keyboard("{Shift>}{Enter}{/Shift}");
    await userEvent.paste("Kitchen and Hall");
    const text = "Check rooms:\nKitchen and Hall";
    await expect(input).toHaveValue(text);
    await userEvent.keyboard("{Enter}{Enter}");
    const conversation = conversationOf(context);
    await expect(conversation.getSnapshot().optimistic?.text).toBe(text);
    await expect(input).toHaveFocus();
    await expect(input).toHaveAttribute("readonly");
    await expect(input).toHaveValue("");
  },
};

export const HistoryFailure: Story = {
  parameters: {
    conversation: {
      error: "Conversation history unavailable",
      needsRecovery: true,
    },
  },
  play: async ({ args, canvas, userEvent }) => {
    const retry = await canvas.findByRole("button", {
      name: "Retry loading history",
    });
    await expect(retry).toBeVisible();
    await expect(canvas.getByRole("alert")).toHaveTextContent(
      "Conversation history unavailable"
    );
    await expect(
      canvas.getByRole("button", { name: "Send message" })
    ).toBeDisabled();
    await userEvent.click(retry);
    await expect(args.actions.onRetryHistory).toHaveBeenCalledOnce();
  },
};

export const PendingReply: Story = {
  play: async (context) => {
    await startTurn(context, "pending");
    const tools = await context.canvas.findByText(
      "Used 1 tool · 1 pending or unknown"
    );
    await waitFor(() => expect(tools).toBeVisible());
    // Pending words wait 600ms before they fade in.
    await waitFor(() =>
      expect(
        context.canvas.getByText("Looking through your home…")
      ).toBeVisible()
    );
    await expect(
      context.canvas.getByRole("textbox", { name: "Ask Hearth" })
    ).toBeDisabled();
  },
};

export const PendingView: Story = {
  play: async (context) => {
    await startTurn(context, "pending-view");
    const preparing = await context.canvas.findByRole("heading", {
      name: "Preparing a view",
    });
    await waitFor(() => expect(preparing).toBeVisible());
    await expect(
      context.canvas.getByRole("textbox", { name: "Ask Hearth" })
    ).toBeDisabled();
  },
};

export const AutomationCreatePreview: Story = {
  parameters: {
    applicationScenario: { messages: "automation-create" },
    conversation: { history: conversationHistory("automation-create") },
  },
  play: async ({ canvas }) => {
    const log = within(await canvas.findByRole("log"));
    await expect(
      await log.findByText("New Automation · not saved")
    ).toBeVisible();
    await expect(
      await log.findByRole("heading", {
        name: "Hallway light at dusk",
        level: 4,
      })
    ).toBeVisible();
    // The proposal draws as a flow preview, its cards named in household words.
    await expect(
      await log.findByRole("article", { name: /^Message: Household,/u })
    ).toBeInTheDocument();
    await expect(
      await log.findByRole("article", { name: /^Action: .*Office plug/u })
    ).toBeInTheDocument();
    await expect(log.getByText("Unsaved draft")).toBeVisible();
    await expect(log.queryByText(/· (?:Added|Changed)/u)).toBeNull();
    await expect(
      log.getByRole("button", { name: "Review and save" })
    ).toBeEnabled();
  },
};

export const AutomationReplacePreview: Story = {
  parameters: {
    applicationScenario: { messages: "automation-replace" },
    conversation: { history: conversationHistory("automation-replace") },
  },
  play: async ({ canvas }) => {
    const log = within(await canvas.findByRole("log"));
    await expect(
      await log.findByText("Changes to revision 3 · not saved")
    ).toBeVisible();
    await expect(log.getByText("Unsaved draft")).toBeVisible();
    await waitFor(() => expect(log.getByText(/· Changed/u)).toBeVisible());
    await expect(
      await log.findByRole("heading", {
        name: "Hallway light before dinner",
        level: 4,
      })
    ).toBeVisible();
    // The proposal draws as a flow preview, its cards named in household words.
    await expect(
      await log.findByRole("article", { name: /^Message: Household,/u })
    ).toBeInTheDocument();
    await expect(
      await log.findByRole("article", { name: /^Action: .*Office plug/u })
    ).toBeInTheDocument();
  },
};

export const AutomationReferencePreview: Story = {
  parameters: {
    applicationScenario: { messages: "automation-reference" },
    conversation: { history: conversationHistory("automation-reference") },
  },
  play: async ({ canvas }) => {
    const log = within(await canvas.findByRole("log"));
    await expect(
      await log.findByText("Saved reference · current definition")
    ).toBeVisible();
    await expect(
      await log.findByRole("heading", {
        name: "Hallway light at dusk",
        level: 4,
      })
    ).toBeVisible();
    // The proposal draws as a flow preview, its cards named in household words.
    await expect(
      await log.findByRole("article", { name: /^Message: Household,/u })
    ).toBeInTheDocument();
    await expect(
      await log.findByRole("article", { name: /^Action: .*Office plug/u })
    ).toBeInTheDocument();
  },
};

/** The Quiet Load Rule: an opened conversation's history appears without motion. */
export const MotionOpenedConversation: Story = {
  name: "Motion · Opened conversation",
  tags: ["motion"],
  parameters: loaded,
  play: async ({ canvas }) => {
    // The reply fades in: found is not yet visible.
    await waitFor(async () =>
      expect(await canvas.findByText(conversationReply)).toBeVisible()
    );
    const names = animationNames(canvas.getByRole("log"));
    await expect(names).not.toContain("motion-arrive");
    await expect(names).not.toContain("motion-resolve");
  },
};

const stubClipboard = (writeText: Clipboard["writeText"]) => {
  const clipboard = Object.getOwnPropertyDescriptor(navigator, "clipboard");
  Object.defineProperty(navigator, "clipboard", {
    configurable: true,
    value: { writeText },
  });
  return () => {
    if (clipboard) {
      Object.defineProperty(navigator, "clipboard", clipboard);
    } else {
      Reflect.deleteProperty(navigator, "clipboard");
    }
  };
};

export const CopyRetry: Story = {
  parameters: loaded,
  beforeEach() {
    const writeText = fn(() => Promise.resolve()).mockRejectedValueOnce(
      new Error("Clipboard blocked")
    );
    return stubClipboard(writeText);
  },
  play: async ({ canvas, userEvent }) => {
    const copy = await canvas.findByRole("button", { name: "Copy response" });
    await userEvent.click(copy);
    const retry = await canvas.findByRole("button", {
      name: "Copy failed · Retry",
    });
    await expect(retry).toHaveFocus();
    await expect(retry).toHaveTextContent("Copy failed · Retry");
    await userEvent.keyboard("{Enter}");
    await expect(
      await canvas.findByRole("button", { name: "Response copied" })
    ).toBe(copy);
  },
};

/** Copy confirms with the check growing in as the copy icon shrinks out. */
export const MotionCopy: Story = {
  name: "Motion · Copy",
  tags: ["motion"],
  parameters: loaded,
  beforeEach: () => stubClipboard(() => Promise.resolve()),
  play: async ({ canvas, userEvent }) => {
    await canvas.findByText(conversationReply);
    const copy = await canvas.findByRole("button", { name: "Copy response" });
    await userEvent.click(copy);
    await expect(
      await canvas.findByRole("button", { name: "Response copied" })
    ).toHaveTextContent("Copied");
  },
};

/**
 * A sent message arrives, the reply arrives with its Hearth label, and its
 * text resolves. The stored history replaces both without remounting them, so
 * their motion completes.
 */
export const MotionMessageArrival: Story = {
  name: "Motion · Message arrival",
  tags: ["motion"],
  play: async (context) => {
    const script = await startTurn(context, "reply");
    const outcome = outcomeOf(script);
    conversationOf(context).apply(outcome.results);
    const log = within(context.canvas.getByRole("log"));
    const reply = await log.findByText(sentReply);
    const sent = log.getByText(prompt);
    const reduced = prefersReducedMotion();
    await expect(
      animationNames(sent.closest("[data-reduced-motion]"))
    ).toContain(reduced ? "motion-fade" : "motion-arrive");
    await expect(
      animationNames(reply.closest('[data-slot="message-markdown"]'))
    ).toContain(reduced ? "motion-fade" : "motion-resolve");
    conversationOf(context).commit(outcome.history);
    await waitFor(() =>
      expect(
        context.canvas.queryByText("Looking through your home…")
      ).not.toBeInTheDocument()
    );
    // Still the arriving elements: the stored copies did not remount them.
    await expect(sent).toBeInTheDocument();
    await expect(reply).toBeInTheDocument();
  },
};

/** While a reply runs, the Hearth icon breathes and the pending words wait 600ms. */
export const MotionWorking: Story = {
  name: "Motion · Working",
  tags: ["motion"],
  play: async (context) => {
    await startTurn(context, "pending");
    await context.canvas.findByText("Used 1 tool · 1 pending or unknown");
    const icon = context.canvasElement.querySelector(
      '[data-slot="reply-icon"]'
    );
    await expect(animationNames(icon)).toStrictEqual(
      prefersReducedMotion() ? [] : ["view-pending"]
    );
    const words = context.canvas.getByText("Looking through your home…");
    await expect(animationNames(words)).toContain("motion-fade");
    await waitFor(() => expect(words).toBeVisible());
  },
};

/** A pending tool's dashed icon turns while the reply runs, and the activity opens. */
export const MotionToolActivity: Story = {
  name: "Motion · Tool activity",
  tags: ["motion"],
  play: async (context) => {
    await startTurn(context, "pending");
    const summary = await context.canvas.findByText(
      "Used 1 tool · 1 pending or unknown"
    );
    const group = summary.closest("button");
    await expect(animationNames(group?.querySelector("svg"))).toStrictEqual(
      prefersReducedMotion() ? [] : ["motion-turn"]
    );
    await context.userEvent.click(summary);
    await expect(group).toHaveAttribute("aria-expanded", "true");
    await waitFor(() =>
      expect(
        context.canvas.getByText("get_entity · outcome unknown or pending")
      ).toBeVisible()
    );
  },
};

/** The same tool goes from waiting to confirmed in the live reply. */
export const MotionToolComplete: Story = {
  name: "Motion · Tool completes",
  tags: ["motion"],
  play: async (context) => {
    const script = await startTurn(context, "tool-complete");
    const waiting = await context.canvas.findByText(
      "Used 1 tool · 1 pending or unknown"
    );
    const pendingIcon = waiting
      .closest("button")
      ?.querySelector('[data-slot="tool-pending-icon"]');
    await waitFor(() => expect(pendingIcon).toBeVisible());
    conversationOf(context).apply(outcomeOf(script).results);
    const summary = await context.canvas.findByText("Used 1 tool", {
      exact: true,
    });
    const reduced = prefersReducedMotion();
    const completeIcon = summary
      .closest("button")
      ?.querySelector('[data-slot="tool-complete-icon"]');
    await expect(animationNames(completeIcon)).toContain(
      reduced ? "motion-fade" : "motion-draw"
    );
    await expect(pendingIcon).toBeInTheDocument();
    await expect(
      pendingIcon
        ?.getAnimations()
        .flatMap((animation) =>
          animation instanceof CSSTransition
            ? [animation.transitionProperty]
            : []
        )
    ).toStrictEqual(reduced ? ["opacity"] : ["opacity", "scale"]);
  },
};

/** The pending placeholders hand off to the committed view in the same reply. */
export const MotionViewReady: Story = {
  name: "Motion · View ready",
  tags: ["motion"],
  play: async (context) => {
    const { canvas } = context;
    const script = await startTurn(context, "view-ready");
    const preparing = await canvas.findByRole("heading", {
      name: "Preparing a view",
    });
    // Core sends the view after the placeholder has appeared, not in the same frame.
    await waitFor(() => expect(preparing).toBeVisible());
    const outcome = outcomeOf(script);
    conversationOf(context).apply(outcome.results);
    const ready = await canvas.findByRole("heading", {
      name: "Morning overview",
    });
    await waitFor(() => expect(ready).toBeVisible());
    await expect(
      canvas.queryByRole("heading", { name: "Preparing a view" })
    ).not.toBeInTheDocument();
    conversationOf(context).commit(outcome.history);
    await expect(
      await canvas.findByRole("switch", { name: "Hallway lamp power" })
    ).toHaveAttribute("aria-checked", "true");
  },
};

/**
 * Two batches in one reply can use the same provider call ID. Each view takes
 * its own place, and the stored history keeps both without remounting them.
 */
export const MotionReusedViewCall: Story = {
  name: "Motion · Two views with a reused call ID",
  tags: ["motion"],
  play: async (context) => {
    const { canvas } = context;
    // A view can swap its placeholder for its card more than once while it
    // arrives, so arriving headings are found afresh each time they're checked.
    const heading = (name: string) => canvas.getByRole("heading", { name });
    const script = await startTurn(context, "reused-view-call");
    const outcome = outcomeOf(script);
    const firstPending = await canvas.findByRole("heading", {
      name: "Preparing a view",
    });
    // Core spaces the batches out; let each placeholder appear before the next one.
    await waitFor(() => expect(firstPending).toBeVisible());
    conversationOf(context).apply(outcome.results);
    await waitFor(() => expect(heading("Morning overview")).toBeVisible());
    const secondPending = await waitFor(() => {
      const pending = heading("Preparing a view");
      expect(pending).not.toBe(firstPending);
      return pending;
    });
    await waitFor(() => expect(secondPending).toBeVisible());
    conversationOf(context).apply(outcome.followup ?? []);
    await waitFor(() => expect(heading("Evening overview")).toBeVisible());
    // The reply fades in: found is not yet visible.
    await waitFor(async () =>
      expect(await canvas.findByText(conversationReply)).toBeVisible()
    );
    // Once arrived, the very same cards must survive the stored history.
    const morning = heading("Morning overview");
    const evening = heading("Evening overview");
    conversationOf(context).commit(outcome.history);
    await waitFor(() =>
      expect(
        canvas.queryByRole("heading", { name: "Preparing a view" })
      ).not.toBeInTheDocument()
    );
    // Not remounted: still the same elements. A fade may still be finishing.
    await expect(morning).toBeInTheDocument();
    await expect(evening).toBeInTheDocument();
    await waitFor(() => expect(morning).toBeVisible());
    await waitFor(() => expect(evening).toBeVisible());
  },
};
