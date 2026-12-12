import type { Meta } from "@storybook/react-vite";
import { expect, waitFor, within } from "storybook/test";

import {
  applicationMeta,
  askTemperature,
  editTitle,
  expectSelectedContextFits,
  longSelectedTitle,
  sendAndWaitForHistory,
} from "../../.storybook/application";
import type {
  ApplicationContext,
  ApplicationStory,
} from "../../.storybook/application";
import {
  conversationPath,
  conversationReply,
  createApplicationHandlers,
  queuedConversationId,
  sentReply,
} from "../../.storybook/application-fixtures";
import { expectNoHorizontalOverflow } from "../../.storybook/play";
import App from "../app";

const meta = {
  title: "Application/Conversation/Sending",
  component: App,
  tags: ["ai-generated", "!autodocs"],
  decorators: applicationMeta.decorators,
  parameters: applicationMeta.parameters,
  argTypes: applicationMeta.argTypes,
  loaders: applicationMeta.loaders,
  beforeEach: applicationMeta.beforeEach,
  render: (_args, { loaded }) => <App router={loaded.router} />,
} satisfies Meta<typeof App>;
export default meta;

const queueDuringReply = async ({ canvas, userEvent }: ApplicationContext) => {
  await expect(
    await canvas.findByRole("button", { name: "Show me the temperatures" })
  ).toBeEnabled();
  await userEvent.click(
    canvas.getByRole("button", { name: "Show me the temperatures" })
  );
  await userEvent.click(
    await canvas.findByRole("link", { name: "Empty conversation" })
  );
  const prompt = await canvas.findByRole("textbox", { name: "Ask Hearth" });
  await waitFor(() => expect(prompt).toBeEnabled());
  await userEvent.type(prompt, "Check the hallway.");
  await userEvent.click(canvas.getByRole("button", { name: "Send message" }));
  await expect(
    await canvas.findByText("Message queued until the current reply finishes.")
  ).toBeVisible();
  await expect(
    canvas.getByRole("button", { name: "Cancel queued message" })
  ).toBeEnabled();
};

export const SendMessage: ApplicationStory = {
  play: async (context) => {
    await askTemperature(context);
    // A reply arrives over a few frames before it is fully visible.
    const reply = await context.canvas.findByText(sentReply);
    await waitFor(() => expect(reply).toBeVisible());
    await expect(
      context.canvas.getByRole("textbox", { name: "Ask Hearth" })
    ).toHaveValue("");
    await waitFor(() =>
      expect(
        context.canvas.queryByText("Looking through your home…")
      ).not.toBeInTheDocument()
    );
  },
};

export const KeyboardSendAtPhoneZoom: ApplicationStory = {
  parameters: {
    viewport: {
      options: {
        zoomedPhone: {
          name: "Phone at 200% zoom",
          styles: { width: "195px", height: "422px" },
        },
      },
    },
  },
  globals: { viewport: { value: "zoomedPhone", isRotated: false } },
  play: async ({ canvas, canvasElement, userEvent }) => {
    const list = await canvas.findByRole("list", {
      name: "Suggested questions",
    });
    const first = await within(list).findByRole("button", {
      name: "Show me the temperatures",
    });
    await canvasElement.ownerDocument.fonts.ready;
    await expectNoHorizontalOverflow(canvasElement);
    const log = canvas.getByRole("log");
    await expect(log.clientWidth).toBeLessThanOrEqual(195);
    await Promise.all(
      within(list)
        .getAllByRole("button")
        .map(async (button) => {
          await expect(button.scrollWidth).toBeLessThanOrEqual(
            button.clientWidth
          );
          await expect(button.scrollHeight).toBeLessThanOrEqual(
            button.clientHeight
          );
          await expect(
            button.getBoundingClientRect().right
          ).toBeLessThanOrEqual(list.getBoundingClientRect().right);
        })
    );
    first.focus();
    await userEvent.tab();
    await expect(
      within(list).getByRole("button", {
        name: "Which devices are unavailable?",
      })
    ).toHaveFocus();
    await expect(
      canvas.queryByRole("button", { name: "Jump to latest" })
    ).not.toBeInTheDocument();
    const prompt = canvas.getByRole("textbox", { name: "Ask Hearth" });
    await userEvent.type(prompt, "What is the living room temperature?");
    await userEvent.keyboard("{Enter}{Enter}");
    await waitFor(() => expect(canvas.getByText(sentReply)).toBeVisible());
    await waitFor(() => expect(prompt).not.toHaveAttribute("readonly"));
    await expect(prompt).toHaveFocus();
    await expect(prompt).toHaveValue("");
    await expect(within(log).getAllByText(sentReply)).toHaveLength(1);
    await expectNoHorizontalOverflow(canvasElement);
  },
};

export const RetryMessage: ApplicationStory = {
  parameters: { applicationScenario: { turn: "fail-once" } },
  play: async (context) => {
    await askTemperature(context);
    const retry = await context.canvas.findByRole("button", {
      name: "Retry message",
    });
    await waitFor(() => expect(retry).toBeEnabled());
    await expect(
      context.canvas.getByRole("textbox", { name: "Ask Hearth" })
    ).toHaveValue("What is the living room temperature?");
    await expect(context.canvas.getByRole("alert")).toHaveTextContent("503");
    await context.userEvent.click(retry);
    await expect(await context.canvas.findByText(sentReply)).toBeVisible();
    await expect(context.canvas.queryByRole("alert")).not.toBeInTheDocument();
  },
};

export const InvalidConversationDraft: ApplicationStory = {
  parameters: { appPath: conversationPath },
  play: async (context) => {
    await context.canvas.findByText(conversationReply);
    await context.userEvent.click(
      context.canvas.getByRole("button", { name: "Open in canvas" })
    );
    await editTitle(context, "");
    await expect(
      context.canvas.getByText(
        "Fix or discard invalid draft edits before sending"
      )
    ).toBeVisible();
    await expect(
      context.canvas.getByRole("button", { name: "Send message" })
    ).toBeDisabled();
  },
};

export const QueuedDuringReply: ApplicationStory = {
  parameters: { applicationScenario: { turn: "queue-collision" } },
  play: queueDuringReply,
};

export const CancelQueuedMessage: ApplicationStory = {
  parameters: { applicationScenario: { turn: "queue-collision" } },
  play: async (context) => {
    await queueDuringReply(context);
    await context.userEvent.click(
      context.canvas.getByRole("button", { name: "Cancel queued message" })
    );
    await waitFor(() =>
      expect(
        context.canvas.queryByText(
          "Message queued until the current reply finishes."
        )
      ).not.toBeInTheDocument()
    );
    await waitFor(() =>
      expect(
        context.canvas.getByText("Looking through your home…")
      ).toBeVisible()
    );
  },
};

export const QueuedAfterFailedReply: ApplicationStory = {
  beforeEach({ msw, parameters }) {
    const { promise: queuedTurnFailure, resolve } =
      Promise.withResolvers<undefined>();
    const release = () => {
      resolve(undefined);
    };
    const listener = new AbortController();
    const sends: Promise<unknown>[] = [];
    msw.events.on(
      "request:start",
      ({ request }: { request: Request }) => {
        const { pathname } = new URL(request.url);
        if (
          request.method === "POST" &&
          pathname.endsWith("/messages/stream")
        ) {
          sends.push(
            request
              .clone()
              .json()
              .then(({ text }) => ({ pathname, text }))
          );
        }
      },
      { signal: listener.signal }
    );
    parameters.queuedSends = sends;
    parameters.releaseQueuedTurn = release;
    msw.use(
      ...createApplicationHandlers({
        turn: "queue-collision",
        queuedTurnFailure,
      })
    );
    return () => {
      listener.abort();
      delete parameters.queuedSends;
      delete parameters.releaseQueuedTurn;
    };
  },
  play: async (context) => {
    await queueDuringReply(context);
    context.parameters.releaseQueuedTurn();
    await expect(await context.canvas.findByRole("alert")).toHaveTextContent(
      "agent turn failed"
    );
    await expect(
      await context.canvas.findByText("Queued message has not been sent.")
    ).toBeVisible();
    await expect(
      await context.canvas.findByText("Used 1 tool · 1 pending or unknown")
    ).toBeVisible();
    await expect(
      context.canvas.getByRole("button", { name: "Send queued message" })
    ).toBeDisabled();
    await expect(
      context.canvas.getByRole("button", { name: "Discard failed prompt" })
    ).toBeEnabled();
    await expect(
      context.canvas.getByRole("button", { name: "Cancel queued message" })
    ).toBeEnabled();
    await expect(
      context.canvas.getByRole("textbox", { name: "Ask Hearth" })
    ).toHaveValue("Check the hallway.");
    const log = within(context.canvas.getByRole("log"));
    await expect(log.getAllByText("Check the hallway.")).toHaveLength(1);
    await expect(
      log.getByText("Show me the temperatures throughout the house.")
    ).toBeVisible();
    await expect(Promise.all(context.parameters.queuedSends)).resolves.toEqual([
      {
        pathname: `/v1/agent/conversations/${queuedConversationId}/messages/stream`,
        text: "Check the hallway.",
      },
    ]);
  },
};

export const SelectedViewMessage: ApplicationStory = {
  parameters: { appPath: conversationPath },
  play: async (context) => {
    await context.canvas.findByText(conversationReply);
    await context.userEvent.click(
      context.canvas.getByRole("button", { name: "Open in canvas" })
    );
    await editTitle(context, longSelectedTitle);
    await expectSelectedContextFits(context);
    await sendAndWaitForHistory(context, () => askTemperature(context));
    await waitFor(() => {
      expect(
        context.canvas.getByRole("textbox", { name: "Ask Hearth" })
      ).toBeEnabled();
      expect(context.canvas.getByText(sentReply)).toBeVisible();
      expect(
        context.canvas.getByText(`Selected view: ${longSelectedTitle}`)
      ).toBeVisible();
    });
  },
};

export const MotionReplyContinuity: ApplicationStory = {
  name: "Motion · Previous reply stays open",
  tags: ["motion"],
  parameters: { appPath: conversationPath },
  play: async (context) => {
    const { canvas, userEvent } = context;
    await canvas.findByText(conversationReply);
    await sendAndWaitForHistory(context, () => askTemperature(context));
    const prompt = canvas.getByRole("textbox", { name: "Ask Hearth" });
    await waitFor(() => expect(prompt).toBeEnabled());
    await expect(await canvas.findByText(sentReply)).toBeVisible();

    const [summary] = canvas
      .getAllByText("Used 1 tool", { exact: true })
      .slice(-1);
    const disclosure = summary.closest("details");
    await userEvent.click(summary);
    await expect(disclosure).toHaveAttribute("open");
    await sendAndWaitForHistory(context, async () => {
      await userEvent.click(prompt);
      await userEvent.paste("Check the hallway too.");
      await userEvent.click(
        canvas.getByRole("button", { name: "Send message" })
      );
    });
    await waitFor(() => expect(prompt).toBeEnabled());
    await expect(canvas.getByText("Check the hallway too.")).toBeVisible();
    await expect(disclosure).toBeInTheDocument();
    await expect(disclosure).toHaveAttribute("open");
  },
};
