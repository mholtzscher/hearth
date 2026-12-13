import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fireEvent, fn, waitFor, within } from "storybook/test";

import {
  conversationPrompt,
  createApplicationHandlers,
} from "../../../.storybook/application-fixtures";
import { ConversationHistory } from "./conversation-history";
import { ConversationsProvider } from "./conversations-provider";

const meta = {
  title: "Components/ConversationHistory",
  component: ConversationHistory,
  tags: ["ai-generated"],
  args: { id: "conversation-history", open: false },
  decorators: [
    (Story, { parameters }) => (
      <ConversationsProvider>
        <div
          className="flex h-120 w-64 flex-col"
          style={{ width: parameters.historyWidth }}
        >
          <Story />
        </div>
      </ConversationsProvider>
    ),
  ],
  parameters: {
    docs: {
      description: {
        component:
          "The sidebar's Recent conversations, grouped by day. Past twelve conversations it adds a search field. It reads the list from `ConversationsProvider`.",
      },
    },
  },
  beforeEach({ msw, parameters }) {
    msw.use(...createApplicationHandlers(parameters.applicationScenario));
  },
} satisfies Meta<typeof ConversationHistory>;
export default meta;
type Story = StoryObj<typeof meta>;

export const TruncatedTitle: Story = {
  args: { onNavigate: fn() },
  parameters: {
    historyWidth: 160,
    applicationScenario: { conversations: "searchable" },
  },
  play: async ({ args, canvas, userEvent }) => {
    const link = await canvas.findByRole("link", { name: conversationPrompt });
    await expect(link.scrollWidth).toBeGreaterThan(link.clientWidth);
    await userEvent.hover(link);
    await expect(canvas.queryByRole("tooltip")).not.toBeInTheDocument();
    await expect(await canvas.findByRole("tooltip")).toHaveTextContent(
      conversationPrompt
    );
    await userEvent.keyboard("{Escape}");
    await waitFor(() =>
      expect(canvas.queryByRole("tooltip")).not.toBeInTheDocument()
    );
    await userEvent.unhover(link);
    const search = canvas.getByRole("searchbox", {
      name: "Search conversations",
    });
    await userEvent.click(search);
    await userEvent.tab();
    await expect(link).toHaveFocus();
    await expect(await canvas.findByRole("tooltip")).toHaveTextContent(
      conversationPrompt
    );
    await userEvent.keyboard("{Escape}");
    await expect(link).toHaveFocus();
    await waitFor(() =>
      expect(canvas.queryByRole("tooltip")).not.toBeInTheDocument()
    );
    await userEvent.tab();
    const short = canvas.getByRole("link", { name: "Check room 1." });
    await expect(short).toHaveFocus();
    await expect(short.scrollWidth).toBeLessThanOrEqual(short.clientWidth);
    await expect(canvas.queryByRole("tooltip")).not.toBeInTheDocument();
    await userEvent.hover(link);
    await expect(await canvas.findByRole("tooltip")).toBeVisible();
    await userEvent.click(link);
    await expect(args.onNavigate).toHaveBeenCalledOnce();
  },
};

export const Search: Story = {
  parameters: { applicationScenario: { conversations: "searchable" } },
  play: async ({ canvas, userEvent }) => {
    const search = await canvas.findByRole("searchbox", {
      name: "Search conversations",
    });
    await userEvent.click(search);
    // Send the first input as one edit: userEvent caches typed text across SDK clears.
    await fireEvent.input(search, { target: { value: "garden" } });
    await expect(search).toHaveValue("garden");
    await expect(
      await canvas.findByText("No conversations match “garden”.")
    ).toBeVisible();
    await userEvent.click(canvas.getByRole("button", { name: "Clear search" }));
    await expect(search).toHaveFocus();
    await expect(search).toHaveValue("");
    await expect(
      canvas.getByRole("link", { name: conversationPrompt })
    ).toBeVisible();
    await userEvent.type(search, "garden");
    await expect(
      within(canvas.getByRole("region", { name: "Recent" })).getByRole("status")
    ).toHaveTextContent("No conversations match “garden”.");
  },
};

export const Empty: Story = {
  parameters: { applicationScenario: { conversations: "empty" } },
  play: async ({ canvas }) => {
    const recent = within(
      await canvas.findByRole("region", { name: "Recent" })
    );
    await expect(
      await recent.findByText("Conversations you start appear here.")
    ).toBeVisible();
  },
};

export const LoadFailure: Story = {
  parameters: { applicationScenario: { conversations: "error" } },
  play: async ({ canvas }) => {
    const recent = within(
      await canvas.findByRole("region", { name: "Recent" })
    );
    await expect(await recent.findByRole("alert")).toHaveTextContent(
      "Could not load conversations."
    );
    const retry = recent.getByRole("button", { name: "Retry" });
    await expect(retry).toBeEnabled();
    await expect(getComputedStyle(retry).height).toBe("44px");
  },
};
