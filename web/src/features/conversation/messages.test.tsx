import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
} from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { ConversationMessages } from "./messages";
import { questionStates } from "./questions";
import type { ConversationItem } from "./runtime";

const reply = (id: string): ConversationItem => ({
  id,
  role: "assistant",
  text: "Checking the rooms.",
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

const messages = (
  item: ConversationItem,
  busy: boolean,
  followedId?: string
) => (
  <ConversationMessages
    select={vi.fn<() => void>()}
    openId={null}
    visible
    threadKey="home"
    historyLoading={false}
    replies={[item]}
    messageId={(message) => message.id}
    questions={questionStates([item])}
    busy={busy}
    followedId={followedId}
  />
);

const copy = () => screen.queryByRole("button", { name: "Copy response" });

describe(ConversationMessages, () => {
  afterEach(() => {
    cleanup();
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("keeps a picked answer visible when its Question is missing", () => {
    render(
      messages(
        {
          id: "row-4",
          role: "user",
          text: "Lamps only",
          answer: { call_id: "ask-1", selected: ["lamps"] },
          activities: [],
          artifacts: [],
        },
        false
      )
    );
    expect(screen.getByText("Lamps only")).toBeTruthy();
  });

  it("announces a rejected clipboard write and retries the original response", async () => {
    const writeText = vi
      .fn<Clipboard["writeText"]>()
      .mockRejectedValueOnce(new Error("Clipboard blocked"))
      .mockResolvedValue(undefined);
    vi.stubGlobal("navigator", {
      userAgent: "jsdom",
      clipboard: { writeText },
    });
    render(messages(reply("7"), false));
    const button = screen.getByRole("button", { name: "Copy response" });
    fireEvent.click(button);
    const retry = await screen.findByRole("button", {
      name: "Copy failed · Retry",
    });
    expect(retry).toBe(button);
    expect(
      screen.getByText("Copy failed · Retry").closest('[aria-live="polite"]')
    ).toBeTruthy();
    fireEvent.click(retry);
    await expect(
      screen.findByRole("button", { name: "Response copied" })
    ).resolves.toBe(button);
    expect(screen.queryByText("Copy failed · Retry")).toBeNull();
    expect(writeText.mock.calls).toStrictEqual([
      ["Checking the rooms."],
      ["Checking the rooms."],
    ]);
  });

  it("keeps copy feedback for three seconds after the last successful copy", async () => {
    vi.useFakeTimers();
    const writeText = vi
      .fn<Clipboard["writeText"]>()
      .mockResolvedValue(undefined);
    vi.stubGlobal("navigator", {
      userAgent: "jsdom",
      clipboard: { writeText },
    });
    render(messages(reply("7"), false));
    const button = screen.getByRole("button", { name: "Copy response" });
    const press = () =>
      act(async () => {
        fireEvent.click(button);
        await vi.advanceTimersByTimeAsync(0);
      });
    await press();
    expect(writeText).toHaveBeenCalledExactlyOnceWith("Checking the rooms.");
    await act(() => vi.advanceTimersByTimeAsync(2000));
    await press();
    await act(() => vi.advanceTimersByTimeAsync(1000));
    expect(screen.getByRole("button", { name: "Response copied" })).toBe(
      button
    );
    await act(() => vi.advanceTimersByTimeAsync(2000));
    expect(screen.getByRole("button", { name: "Copy response" })).toBe(button);
  });

  it.each([
    { busy: false, followedId: "7" },
    { busy: true, followedId: "8" },
  ])(
    "preserves unresolved results when following stops (busy: $busy, followed: $followedId)",
    ({ busy, followedId }) => {
      const { rerender } = render(messages(reply("7"), true, "7"));
      expect(copy()).toBeNull();
      fireEvent.click(
        screen.getByRole("button", {
          name: "Used 1 tool · 1 pending or unknown",
        })
      );
      const pending = "list_entities · outcome unknown or pending";
      expect(screen.getByRole("button", { name: pending })).toBeTruthy();
      rerender(messages(reply("7"), busy, followedId));
      expect(copy()).toBeTruthy();
      expect(screen.getByRole("button", { name: pending })).toBeTruthy();
    }
  );

  it("renders a shown Question separately from ordinary tool activity", () => {
    const question = {
      question: "Which room?",
      options: [
        { id: "a", label: "Kitchen" },
        { id: "b", label: "Hall" },
      ],
    };
    render(
      messages(
        {
          ...reply("8"),
          activities: [
            ...reply("8").activities,
            {
              id: "ask-1",
              key: "ask",
              name: "ask_user",
              arguments: JSON.stringify(question),
              result: "Question shown.",
            },
          ],
        },
        false
      )
    );
    expect(
      screen.getByRole("heading", { name: question.question })
    ).toBeTruthy();
    fireEvent.click(
      screen.getByRole("button", { name: "Used 1 tool · 1 pending or unknown" })
    );
    expect(screen.getByRole("button", { name: /list_entities/u })).toBeTruthy();
    expect(screen.queryByText(/ask_user/u)).toBeNull();
  });

  it("renders GFM tables and skips raw HTML while the reply is live", () => {
    render(
      messages(
        {
          ...reply("live"),
          text: "| Room | °C |\n| --- | --- |\n| Hall | 21 |\n\n<script>unsafe()</script>",
        },
        true
      )
    );
    expect(screen.getByRole("cell", { name: "Hall" })).toBeTruthy();
    expect(screen.queryByText(/unsafe/u)).toBeNull();
    expect(screen.queryByRole("button", { name: "Copy response" })).toBeNull();
  });
});
