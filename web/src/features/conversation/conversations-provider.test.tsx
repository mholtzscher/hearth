import {
  act,
  cleanup,
  fireEvent,
  render,
  renderHook,
  screen,
  waitFor,
} from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";

import { HearthQueryProvider } from "../../api/query-provider";
import { ConversationHistory } from "./conversation-history";
import {
  ConversationsProvider,
  useConversations,
} from "./conversations-provider";

const questions = (title: string) =>
  Response.json({
    starter_questions: [{ title, prompt: title }],
    enabled: true,
    generated_at: null,
  });

const Controls = () => {
  const { session, refresh } = useConversations();
  return (
    <>
      <button
        type="button"
        onClick={() => {
          session("new").send("Temporary preview", {
            context: undefined,
            draftVersion: 0,
            onCreated: () => {},
          });
        }}
      >
        Create conversation
      </button>
      <button type="button" onClick={refresh}>
        Refresh recent
      </button>
      <ConversationHistory id="recent" open />
    </>
  );
};

const mount = () =>
  renderHook(useConversations, {
    wrapper: ({ children }) => (
      <HearthQueryProvider>
        <ConversationsProvider>{children}</ConversationsProvider>
      </HearthQueryProvider>
    ),
  });

describe(ConversationsProvider, () => {
  afterEach(() => {
    cleanup();
    localStorage.clear();
    vi.unstubAllGlobals();
  });

  it("respects a cleared Automation tag after saving a create draft", async () => {
    let tagged = true;
    vi.stubGlobal("fetch", (input: string) =>
      Promise.resolve(
        String(input).endsWith("/conversations")
          ? Response.json({
              conversations: [
                {
                  id: "c-created",
                  preview: tagged ? "Create" : "Ordinary",
                  created_at: "",
                  message_count: 1,
                  automation: tagged ? { name: "Hallway" } : undefined,
                },
              ],
            })
          : questions("First")
      )
    );
    const { result } = mount();
    await waitFor(() => expect(result.current.conversations).toHaveLength(1));
    act(() => result.current.associateAutomation("c-created", "hallway", []));
    expect(result.current.conversations[0]?.automation?.automation_id).toBe(
      "hallway"
    );
    tagged = false;
    act(() => result.current.refresh());
    await waitFor(() =>
      expect(result.current.conversations[0]?.preview).toBe("Ordinary")
    );
    expect(result.current.conversations[0]?.automation).toBeUndefined();
  });

  it("links only the create artifacts saved from a conversation, including after reload", () => {
    vi.stubGlobal("fetch", () =>
      Promise.resolve(Response.json({ conversations: [] }))
    );
    const first = mount();
    act(() =>
      first.result.current.associateAutomation("chat", "first", [
        "proposal",
        "change",
      ])
    );
    expect(
      first.result.current.linkedAutomationId("chat", "second")
    ).toBeUndefined();
    act(() =>
      first.result.current.associateAutomation("chat", "another", ["second"])
    );
    first.unmount();
    const { result } = mount();
    expect(result.current.linkedAutomationId("chat", "proposal")).toBe("first");
    expect(result.current.linkedAutomationId("chat", "change")).toBe("first");
    expect(result.current.linkedAutomationId("chat", "second")).toBe("another");
    expect(result.current.linkedAutomationId("chat", "third")).toBeUndefined();
  });

  it("keeps regenerated questions when an older read finishes last", async () => {
    const pending = Promise.withResolvers<Response>();
    let reads = 0;
    let writes = 0;
    vi.stubGlobal(
      "fetch",
      vi.fn<typeof fetch>((input, init) => {
        if (String(input).endsWith("/conversations")) {
          return Promise.resolve(Response.json({ conversations: [] }));
        }
        if (init?.method === "POST") {
          writes += 1;
          return Promise.resolve(questions("New"));
        }
        reads += 1;
        return reads === 1
          ? Promise.resolve(questions("First"))
          : pending.promise;
      })
    );
    const { result } = mount();
    const title = () => result.current.starterQuestions?.[0]?.title;
    await waitFor(() => expect(title()).toBe("First"));
    act(() => result.current.refreshStarterQuestions());
    await waitFor(() => expect(reads).toBe(2));
    await act(async () => {
      await result.current.regenerateStarterQuestions();
    });
    await waitFor(() => expect(title()).toBe("New"));
    await act(async () => {
      pending.resolve(questions("Stale"));
      await pending.promise;
      window.dispatchEvent(new Event("online"));
    });
    expect(title()).toBe("New");
    expect(writes).toBe(1);
    expect(reads).toBe(2);
  });

  it("removes acknowledged creation previews so pruned conversations do not reappear", async () => {
    let created = false;
    let pruned = false;
    vi.stubGlobal(
      "fetch",
      vi.fn<typeof fetch>((input, init) => {
        const path = String(input);
        if (path === "/v1/agent/conversations" && init?.method === "POST") {
          created = true;
          return Promise.resolve(new Response('{"id":"c-created"}'));
        }
        if (path.endsWith("/messages/stream")) {
          return Promise.resolve(
            new Response('data: {"type":"turn.finished"}\n\n')
          );
        }
        if (path.endsWith("/messages")) {
          return Promise.resolve(new Response('{"messages":[]}'));
        }
        return Promise.resolve(
          Response.json({
            conversations:
              created && !pruned
                ? [
                    {
                      id: "c-created",
                      preview: "Server preview",
                      created_at: "",
                      message_count: 1,
                    },
                  ]
                : [],
          })
        );
      })
    );
    const router = createMemoryRouter([
      {
        path: "/",
        element: (
          <ConversationsProvider>
            <Controls />
          </ConversationsProvider>
        ),
      },
    ]);
    render(<RouterProvider router={router} />, {
      wrapper: HearthQueryProvider,
    });
    fireEvent.click(
      screen.getByRole("button", { name: "Create conversation" })
    );
    await expect(
      screen.findByRole("link", { name: "Server preview" })
    ).resolves.toBeTruthy();
    pruned = true;
    fireEvent.click(screen.getByRole("button", { name: "Refresh recent" }));
    await waitFor(() => expect(screen.queryByRole("link")).toBeNull());
    expect(screen.queryByText("Temporary preview")).toBeNull();
  });
});
