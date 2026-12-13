import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { createAgent } from "@ui-sdk/react/agent";
import { Drawer, DrawerContent } from "@ui-sdk/react/drawer";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";

import { HearthQueryProvider } from "../../api/query-provider";
import { ConversationHistory } from "./conversation-history";
import { ConversationsProvider } from "./conversations-provider";

const hoursAgo = (hours: number) =>
  new Date(Date.now() - hours * 3600e3).toISOString();
const conversation = (id: string, preview: string, hours: number) => ({
  id,
  created_at: hoursAgo(hours),
  last_message_at: hoursAgo(hours),
  message_count: 2,
  preview,
});
const longConversations = () => [
  conversation("garage", "Is the garage door open?", 0),
  ...Array.from({ length: 12 }, (_, index) =>
    conversation(`c${index}`, `Temperature check ${index}`, 30 + index)
  ),
];

const renderHistory = (
  conversations: unknown[],
  onOpenChange?: (open: boolean) => void
) => {
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>((input) => {
      if (String(input) !== "/v1/agent/conversations") {
        throw new Error(`Unexpected request ${String(input)}`);
      }
      return Promise.resolve(Response.json({ conversations }));
    })
  );
  const history = <ConversationHistory id="history" open={!!onOpenChange} />;
  render(
    <HearthQueryProvider>
      <MemoryRouter>
        <ConversationsProvider>
          {onOpenChange ? (
            <Drawer defaultOpen side="left" onOpenChange={onOpenChange}>
              <DrawerContent aria-label="Recent conversations">
                {history}
              </DrawerContent>
            </Drawer>
          ) : (
            history
          )}
        </ConversationsProvider>
      </MemoryRouter>
    </HearthQueryProvider>
  );
  return within(screen.getByRole("region", { name: "Recent" }));
};

describe(ConversationHistory, () => {
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it("lists conversations under date headings without a search field for a short list", async () => {
    const recent = renderHistory([
      conversation("c1", "Kitchen lights", 0),
      conversation("c2", "Garage door", 24 * 10),
    ]);
    await expect(
      recent.findByRole("link", { name: "Kitchen lights" })
    ).resolves.toBeTruthy();
    expect(
      recent
        .getAllByRole("heading", { level: 3 })
        .map((heading) => heading.textContent)
    ).toStrictEqual(["Today", "Previous 30 days"]);
    expect(recent.queryByRole("searchbox")).toBeNull();
  });

  it("filters a long list by preview and says when nothing matches", async () => {
    const recent = renderHistory(longConversations());
    const search = await recent.findByRole("searchbox", {
      name: "Search conversations",
    });
    expect(search.dataset.size).toBe("auto");
    fireEvent.input(search, { target: { value: "  GARAGE " } });
    expect(
      recent.getAllByRole("link").map((link) => link.textContent)
    ).toStrictEqual(["Is the garage door open?"]);
    expect(
      recent
        .getAllByRole("heading", { level: 3 })
        .map((heading) => heading.textContent)
    ).toStrictEqual(["Today"]);
    fireEvent.input(search, { target: { value: "porch" } });
    expect(recent.getByRole("status").textContent).toBe(
      "No conversations match “porch”."
    );
    expect(recent.queryAllByRole("link")).toHaveLength(0);
  });

  it("clears a filled search on Escape and dismisses the drawer on the next Escape", async () => {
    vi.stubGlobal(
      "ResizeObserver",
      class {
        observe = vi.fn<ResizeObserver["observe"]>();
        disconnect = vi.fn<ResizeObserver["disconnect"]>();
      }
    );
    const onOpenChange = vi.fn<(open: boolean) => void>();
    const recent = renderHistory(longConversations(), onOpenChange);
    const search = await recent.findByRole("searchbox", {
      name: "Search conversations",
    });
    search.focus();
    fireEvent.input(search, { target: { value: "  GARAGE " } });
    fireEvent.input(search, { target: { value: "porch" } });
    fireEvent.keyDown(search, { key: "Escape" });
    expect(onOpenChange).not.toHaveBeenCalled();
    expect(search).toHaveProperty("value", "");
    expect(document.activeElement).toBe(search);
    expect(recent.getAllByRole("link")).toHaveLength(13);
    fireEvent.keyDown(search, { key: "Escape" });
    await waitFor(() =>
      expect(onOpenChange.mock.calls.map(([open]) => open)).toStrictEqual([
        false,
      ])
    );
  });

  it("focuses the search after clearing it with the clear button", async () => {
    const recent = renderHistory(longConversations());
    const search = await recent.findByRole("searchbox", {
      name: "Search conversations",
    });
    fireEvent.input(search, { target: { value: "  GARAGE " } });
    fireEvent.input(search, { target: { value: "porch" } });
    fireEvent.keyDown(search, { key: "Escape" });
    const agent = createAgent();
    const result = await agent.act({
      steps: [
        { ref: "Search conversations", action: "setValue", args: ["garage"] },
      ],
    });
    expect(result).toMatchObject({ ok: true });
    expect(search).toHaveProperty("value", "garage");
    const clear = recent.getByRole("button", { name: "Clear search" });
    expect(clear.dataset.size).toBe("icon-touch");
    fireEvent.click(clear);
    expect(search).toHaveProperty("value", "");
    expect(document.activeElement).toBe(search);
  });
});
