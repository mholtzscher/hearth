import { afterEach, describe, expect, it, vi } from "vitest";

import type { TurnState } from "../../api/agent";
import { parseAutomationResponse } from "../../api/automation-json";
import type { Automation } from "../../api/types";
import { fromSavedAutomation } from "../automations/document";
import { applySuggestion } from "../workspace/artifact-selection";
import {
  ConversationSession,
  FOLLOW_INTERVAL_MS,
} from "./conversation-session";
import {
  completedMessages,
  failedTurn,
  runningTurn,
} from "./conversation-test-fixtures";
import { questionStates } from "./questions";
import { groupReplies } from "./runtime";
import { conversationItems } from "./thread-messages";

const options = { context: undefined, draftVersion: 0, onCreated: () => {} };
const json = (value: unknown) => Response.json(value);

const queueDuringTurn = async () => {
  let turn: TurnState | undefined;
  let controller!: ReadableStreamDefaultController<Uint8Array>;
  let failHistory = false;
  const sent: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(input);
      if (path === "/v1/agent/conversations") {
        return json({ id: "canonical" });
      }
      if (path.endsWith("/messages/stream")) {
        sent.push(JSON.parse(String(init?.body)).text);
        if (sent.length > 1) {
          turn = undefined;
          return new Response(
            'data: {"type":"turn.finished","reply":"Queued reply"}\n\n'
          );
        }
        turn = runningTurn;
        return new Response(
          new ReadableStream({
            start(value) {
              controller = value;
            },
          })
        );
      }
      return failHistory
        ? new Response('{"detail":"History unavailable"}', { status: 503 })
        : json({
            messages:
              sent.length > 1 ? completedMessages(sent[1], "Queued reply") : [],
            turn,
          });
    })
  );
  const owner: ConversationSession = new ConversationSession(
    "canonical",
    "canonical",
    () => owner,
    () => {},
    () => {}
  );
  await owner.load();
  const first = owner.send("First prompt", options);
  const creating = new ConversationSession(
    "new",
    undefined,
    () => owner,
    () => {},
    () => {}
  );
  const handedOff = creating.send("Original queued prompt", options);
  const fail = async (historyFailure: boolean) => {
    failHistory = historyFailure;
    turn = failedTurn(sent[0]);
    controller.enqueue(
      new TextEncoder().encode(
        `data: ${JSON.stringify({ type: "turn.failed", error: turn.error })}\n\n`
      )
    );
    controller.close();
    await first;
    await handedOff;
  };
  return {
    owner,
    sent,
    fail,
    recover: () => {
      failHistory = false;
      return owner.load();
    },
  };
};

// Rows and fetch scripts for following a turn Core runs without this page.
const userRow = (text: string) => ({
  message_id: 1,
  role: "user",
  content: text,
  created_at: "",
});
const replyRow = (text: string) => ({
  message_id: 2,
  role: "assistant",
  content: text,
  created_at: "",
});
const running = { state: "running", started_at: "2026-11-25T02:28:58Z" };

// Serves each history read from the next scripted body, repeating the last.
const scriptHistory = (bodies: unknown[]) => {
  const reads: number[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((input: RequestInfo | URL) => {
      const path = String(input);
      if (!path.endsWith("/messages")) {
        throw new Error(`Unexpected request ${path}`);
      }
      reads.push(Date.now());
      return json(bodies[Math.min(reads.length, bodies.length) - 1]);
    })
  );
  return reads;
};
const session = (settled = vi.fn<() => void>()) => ({
  settled,
  conversation: new ConversationSession(
    "conv",
    "conv",
    () => {
      throw new Error("no creation expected");
    },
    settled,
    () => {}
  ),
});

describe(ConversationSession, () => {
  afterEach(() => vi.unstubAllGlobals());

  it("folds a Question when Core stores the pick, before the reply finishes", async () => {
    const answer = { call_id: "ask", selected: ["bedside"] };
    const question = {
      question: "Which light?",
      options: [
        { id: "bedside", label: "Bedside light" },
        { id: "other", label: "Other" },
      ],
    };
    const messages = [
      userRow("Turn on the bedroom light"),
      {
        ...replyRow(""),
        calls: [
          { id: "ask", name: "ask_user", arguments: JSON.stringify(question) },
        ],
      },
      {
        message_id: 3,
        role: "tool",
        content: "Question shown.",
        tool_call_id: "ask",
        created_at: "",
      },
    ];
    let stream!: ReadableStreamDefaultController<Uint8Array>;
    const body = new ReadableStream<Uint8Array>({
      start(controller) {
        stream = controller;
      },
    });
    const stored = [
      ...messages,
      { ...userRow("Bedside light"), message_id: 4, answer },
    ];
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValueOnce(json({ messages }))
        .mockResolvedValueOnce(
          new Response('{"detail":"Try again"}', { status: 400 })
        )
        .mockResolvedValueOnce(json({ messages }))
        .mockResolvedValueOnce(new Response(body))
        .mockResolvedValueOnce(json({ messages: stored }))
        .mockResolvedValueOnce(json({ messages: stored }))
    );
    const { conversation } = session();
    const card = () =>
      questionStates(
        groupReplies(conversationItems(conversation.getSnapshot()))
      ).get("row-2:ask");
    const pick = () =>
      conversation.send("Bedside light", { ...options, answer });
    await conversation.load();
    await pick();
    expect(conversation.getSnapshot().error).toBeTruthy();
    expect(card()?.state).toBe("open");

    const sending = pick();
    expect(card()?.state).toBe("sending");
    stream.enqueue(
      new TextEncoder().encode('data: {"type":"turn.started"}\n\n')
    );
    await vi.waitFor(() => expect(card()?.state).toBe("answered"));
    stream.enqueue(
      new TextEncoder().encode(
        'data: {"type":"turn.finished","reply":"Done"}\n\n'
      )
    );
    stream.close();
    await sending;
    await conversation.load();
    expect(card()).toMatchObject({ state: "answered", selected: ["bedside"] });
  });

  it.each([true, false])(
    "applies Goodnight changes once across reconciliation and history reload (streamed: %s)",
    async (streamed) => {
      const automation_id = "aut_019a5b00-0000-7000-8000-000000000001";
      const base = {
        mode: "replace",
        automation_id,
        expected_revision: 1,
      } as const;
      const lights = ["hallway", "living_room"].map((id, index) => ({
        id,
        kind: "command",
        operation: "set",
        parameters: { value: false },
        entity_id: `ent_019a5b00-0000-7000-8000-00000000000${index}`,
      }));
      const quiet = {
        name: "Goodnight",
        enabled: true,
        triggers: [{ id: "daily", kind: "cron", expression: "30 22 * * *" }],
        steps: lights,
      };
      const notification = {
        id: "notify",
        kind: "notification",
        destination_id: "ndst_019a5b00-0000-7000-8000-000000000001",
        title: "Goodnight",
        message: "The lights are off. Goodnight!",
      };
      const whimsical = {
        ...notification,
        title: "Goodnight, dreamer",
        message:
          "The lights are tucked in and the stars are on duty. Sweet dreams!",
      };
      const saved = { ...quiet, steps: [...lights, notification] };
      const restored = { ...quiet, steps: [...lights, whimsical] };
      const remove = {
        kind: "hearth.automation_changes",
        schema_version: 1,
        artifact_id: "aart_019a5b00-0000-7000-8000-000000000001",
        base: { ...base, definition_sha256: "a".repeat(64) },
        summary: "Remove the Goodnight notification message",
        changes: [{ op: "remove", target: "step:notify" }],
        definition_json: JSON.stringify(quiet),
      };
      const insert = {
        ...remove,
        artifact_id: "aart_019a5b00-0000-7000-8000-000000000002",
        base: { ...base, definition_sha256: "b".repeat(64) },
        summary: "Re-add the Goodnight message with a whimsical wording",
        changes: [
          {
            op: "insert",
            at: { into: "steps", position: "end" },
            value: whimsical,
          },
        ],
        definition_json: JSON.stringify(restored),
      };
      const messages: unknown[] = [];
      const turns = [remove, insert];
      vi.stubGlobal("fetch", (input: RequestInfo | URL, init?: RequestInit) => {
        if (!String(input).endsWith("/messages/stream")) {
          return json({ messages });
        }
        const { text, automation_context } = JSON.parse(String(init?.body));
        const artifact = turns.shift();
        const name = "propose_automation_changes";
        const call_id = `call-${messages.length}`;
        const first = messages.length + 1;
        messages.push(
          { ...userRow(text), message_id: first, automation_context },
          {
            ...replyRow(""),
            message_id: first + 1,
            calls: [{ id: call_id, name, arguments: "{}" }],
          },
          {
            role: "tool",
            message_id: first + 2,
            content: "ok",
            created_at: "",
            tool_call_id: call_id,
            tool_name: name,
            artifacts: streamed ? [artifact] : [remove, insert],
          }
        );
        if (!streamed) {
          return new Response("");
        }
        const event = { type: "automation.presented", call_id, artifact };
        return new Response(
          `data: ${JSON.stringify(event)}\n\ndata: {"type":"turn.finished","reply":"Done"}\n\n`
        );
      });
      let draft = fromSavedAutomation(
        parseAutomationResponse<Automation>(
          JSON.stringify({
            id: automation_id,
            revision: 1,
            created_at: "now",
            updated_at: "now",
            definition: saved,
          })
        )
      );
      const statuses: string[] = [];
      const { conversation } = session();
      await conversation.load();
      conversation.subscribeArtifacts(({ artifact }) => {
        if (artifact.kind === "hearth.automation_changes") {
          const result = applySuggestion(draft, artifact);
          ({ draft } = result);
          statuses.push(result.status);
        }
      });
      const send = (text: string) =>
        conversation.send(text, {
          ...options,
          context: { ...base, definition_json: draft.document.source },
        });
      await send("remove the message");
      expect(JSON.parse(draft.document.source)).toStrictEqual(
        streamed ? quiet : restored
      );
      if (streamed) {
        await send("re-add the message but make it whimsical");
      }
      expect(JSON.parse(draft.document.source)).toStrictEqual(restored);
      expect(statuses).toStrictEqual([
        "Applied to the draft",
        "Applied to the draft",
      ]);

      const refreshed = session().conversation;
      const receive = vi.fn<() => void>();
      refreshed.subscribeArtifacts(receive);
      await refreshed.load();
      expect(
        refreshed.getSnapshot().items.flatMap((item) => item.artifacts)
      ).toHaveLength(2);
      expect(receive).not.toHaveBeenCalled();
    }
  );

  it("loads an existing canonical owner before handing it a newly created prompt", async () => {
    let resolveHistory!: (value: Response) => void;
    const sent: string[] = [];
    let reads = 0;
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const path = String(input);
        if (path === "/v1/agent/conversations") {
          return json({ id: "canonical" });
        }
        if (path.endsWith("/messages/stream")) {
          sent.push(JSON.parse(String(init?.body)).text);
          return new Response('data: {"type":"turn.finished"}\n\n');
        }
        reads += 1;
        if (reads === 1) {
          const pending = Promise.withResolvers<Response>();
          resolveHistory = pending.resolve;
          return pending.promise;
        }
        return json({ messages: [] });
      })
    );
    const owner: ConversationSession = new ConversationSession(
      "canonical",
      "canonical",
      () => owner,
      () => {},
      () => {}
    );
    const creating = new ConversationSession(
      "new",
      undefined,
      () => owner,
      () => {},
      () => {}
    );
    const sending = creating.send("Original prompt", options);
    await vi.waitFor(() => expect(resolveHistory).toBeDefined());
    expect(owner.getSnapshot().queued?.text).toBe("Original prompt");
    expect(sent).toStrictEqual([]);
    resolveHistory(json({ messages: [] }));
    await sending;
    expect(sent).toStrictEqual(["Original prompt"]);
    expect(owner.getSnapshot().queued).toBeNull();
  });

  it.each([false, true])(
    "preserves both prompts and blocks the queue until discard (history unavailable: %s)",
    async (historyFailure) => {
      const { owner, sent, fail, recover } = await queueDuringTurn();
      await vi.waitFor(() =>
        expect(owner.getSnapshot().queued?.text).toBe("Original queued prompt")
      );
      await fail(historyFailure);
      const blocked = {
        sent: ["First prompt"],
        failedPrompt: "First prompt",
        queued: { text: "Original queued prompt" },
      };
      expect({ ...owner.getSnapshot(), sent }).toMatchObject({
        ...blocked,
        needsRecovery: historyFailure,
      });
      if (historyFailure) {
        await recover();
      }
      await owner.sendQueued();
      expect({ ...owner.getSnapshot(), sent }).toMatchObject({
        ...blocked,
        needsRecovery: false,
        error: "agent turn failed",
        failedTurn: historyFailure ? "2026-11-09T10:00:30Z" : "",
      });
      owner.discardFailedPrompt();
      await owner.sendQueued();
      expect({ ...owner.getSnapshot(), sent }).toMatchObject({
        sent: ["First prompt", "Original queued prompt"],
        queued: null,
        failedPrompt: "",
        error: "",
      });
    }
  );

  describe("following a turn Core runs without this page", () => {
    afterEach(() => vi.useRealTimers());

    it("stays busy while Core reports the turn running and shows the reply once it ends", async () => {
      vi.useFakeTimers();
      const reads = scriptHistory([
        { messages: [userRow("Which sensors are offline?")], turn: running },
        { messages: [userRow("Which sensors are offline?")], turn: running },
        {
          messages: [
            userRow("Which sensors are offline?"),
            replyRow("Two are offline."),
          ],
        },
      ]);
      const { conversation, settled } = session();
      const loading = conversation.load();
      await vi.advanceTimersByTimeAsync(0);
      expect(conversation.getSnapshot()).toMatchObject({
        busy: true,
        following: true,
      });
      await vi.advanceTimersByTimeAsync(FOLLOW_INTERVAL_MS);
      expect([reads.length, conversation.getSnapshot().busy]).toStrictEqual([
        2,
        true,
      ]);
      await vi.advanceTimersByTimeAsync(FOLLOW_INTERVAL_MS);
      await loading;
      const state = conversation.getSnapshot();
      expect(state).toMatchObject({ busy: false, following: false, error: "" });
      expect(state.items.at(-1)?.text).toBe("Two are offline.");
      expect(settled).toHaveBeenCalledOnce();
    });

    it("reads again as soon as the page becomes visible", async () => {
      vi.useFakeTimers();
      const reads = scriptHistory([
        { messages: [userRow("Status?")], turn: running },
        { messages: [userRow("Status?"), replyRow("All good.")] },
      ]);
      const { conversation } = session();
      const loading = conversation.load();
      await vi.advanceTimersByTimeAsync(0);
      expect(reads).toHaveLength(1);
      document.dispatchEvent(new Event("visibilitychange"));
      await loading;
      expect(reads).toHaveLength(2);
      expect(conversation.getSnapshot().busy).toBeFalsy();
    });

    it("offers a failed turn's own prompt once and not again after it is discarded", async () => {
      // The failed turn never saved its prompt, so history still ends with an
      // earlier, answered one; only the turn's own prompt may be offered.
      const failed = {
        state: "failed",
        started_at: "2026-11-25T02:28:58Z",
        error: "agent turn timed out",
        prompt: "Chart the garage",
      };
      scriptHistory([
        {
          messages: [userRow("Earlier question"), replyRow("Earlier answer")],
          turn: failed,
        },
      ]);
      const { conversation } = session();
      await conversation.load();
      expect(conversation.getSnapshot()).toMatchObject({
        error: "agent turn timed out",
        failedPrompt: "Chart the garage",
      });
      conversation.discardFailedPrompt();
      await conversation.load();
      expect(conversation.getSnapshot().failedPrompt).toBe("");
    });

    it("follows a turn whose stream dropped instead of failing it", async () => {
      vi.useFakeTimers();
      let historyReads = 0;
      vi.stubGlobal(
        "fetch",
        vi.fn((input: RequestInfo | URL) => {
          const path = String(input);
          if (path.endsWith("/messages/stream")) {
            return new Response('data: {"type":"turn.started"}\n\n');
          }
          historyReads += 1;
          if (historyReads === 1) {
            return json({ messages: [] });
          }
          return json(
            historyReads < 4
              ? { messages: [userRow("Which sensors?")], turn: running }
              : { messages: [userRow("Which sensors?"), replyRow("Two.")] }
          );
        })
      );
      const { conversation } = session();
      await conversation.load();
      const sending = conversation.send("Which sensors?", options);
      await vi.advanceTimersByTimeAsync(0);
      expect(conversation.getSnapshot()).toMatchObject({
        busy: true,
        following: true,
        error: "",
        failedPrompt: "",
      });
      await vi.advanceTimersByTimeAsync(FOLLOW_INTERVAL_MS * 2);
      await sending;
      expect(conversation.getSnapshot()).toMatchObject({
        busy: false,
        error: "",
        failedPrompt: "",
      });
      expect(conversation.getSnapshot().items.at(-1)?.text).toBe("Two.");
    });

    it("delays foreground recovery after a buffered event without requiring another visibility change", async () => {
      vi.useFakeTimers();
      let stream!: ReadableStreamDefaultController<Uint8Array>;
      let sends = 0;
      let reads = 0;
      vi.stubGlobal("fetch", (input: RequestInfo | URL) => {
        if (String(input).endsWith("/messages/stream")) {
          sends += 1;
          return new Response(
            new ReadableStream({
              start(controller) {
                stream = controller;
              },
            })
          );
        }
        reads += 1;
        if (reads === 1) {
          return json({ messages: [] });
        }
        return json(
          reads === 2
            ? { messages: [userRow("Status?")], turn: running }
            : { messages: [userRow("Status?"), replyRow("All good.")] }
        );
      });
      const { conversation, settled } = session();
      await conversation.load();
      const sending = conversation.send("Status?", options);
      document.dispatchEvent(new Event("visibilitychange"));
      await vi.advanceTimersByTimeAsync(FOLLOW_INTERVAL_MS);
      expect(conversation.getSnapshot().optimistic?.text).toBe("Status?");

      const encoder = new TextEncoder();
      stream.enqueue(encoder.encode('data: {"type":"turn.started"}\n\n'));
      await vi.advanceTimersByTimeAsync(0);
      document.dispatchEvent(new Event("visibilitychange"));
      await vi.advanceTimersByTimeAsync(FOLLOW_INTERVAL_MS / 2);
      stream.enqueue(
        encoder.encode(
          'data: {"type":"tool.started","call_id":"1","name":"status"}\n\n'
        )
      );
      await vi.advanceTimersByTimeAsync(FOLLOW_INTERVAL_MS / 2);
      expect(reads).toBe(1);

      await vi.advanceTimersByTimeAsync(FOLLOW_INTERVAL_MS / 2);
      expect(conversation.getSnapshot().following).toBeTruthy();
      await vi.advanceTimersByTimeAsync(FOLLOW_INTERVAL_MS);
      await sending;

      stream.enqueue(
        encoder.encode('data: {"type":"turn.failed","error":"Late"}\n\n')
      );
      stream.close();
      await vi.advanceTimersByTimeAsync(0);
      expect(conversation.getSnapshot()).toMatchObject({
        busy: false,
        live: null,
        failedPrompt: "",
        error: "",
        items: [{ text: "Status?" }, { text: "All good." }],
      });
      expect({ sends, completions: settled.mock.calls.length }).toStrictEqual({
        sends: 1,
        completions: 1,
      });
    });

    it("stops following when disposed without settling", async () => {
      vi.useFakeTimers();
      const reads = scriptHistory([
        { messages: [userRow("Status?")], turn: running },
      ]);
      const { conversation, settled } = session();
      const loading = conversation.load();
      await vi.advanceTimersByTimeAsync(0);
      conversation.dispose();
      await loading;
      await vi.advanceTimersByTimeAsync(FOLLOW_INTERVAL_MS * 3);
      expect(reads).toHaveLength(1);
      expect(settled).not.toHaveBeenCalled();
    });

    it("stops following on a client error such as a pruned conversation", async () => {
      vi.useFakeTimers();
      let reads = 0;
      vi.stubGlobal(
        "fetch",
        vi.fn(() => {
          reads += 1;
          return reads === 1
            ? json({ messages: [userRow("Status?")], turn: running })
            : new Response('{"detail":"agent conversation not found"}', {
                status: 404,
              });
        })
      );
      const { conversation } = session();
      const loading = conversation.load();
      await vi.advanceTimersByTimeAsync(FOLLOW_INTERVAL_MS);
      await loading;
      expect(conversation.getSnapshot()).toMatchObject({
        busy: false,
        needsRecovery: true,
        error: "agent conversation not found",
      });
    });

    it("offers a dropped prompt Core never recorded even when an older turn failed", async () => {
      const olderFailure = {
        state: "failed",
        started_at: "2026-11-25T01:00:00Z",
        error: "agent turn failed",
      };
      let historyReads = 0;
      vi.stubGlobal(
        "fetch",
        vi.fn((input: RequestInfo | URL) => {
          if (String(input).endsWith("/messages/stream")) {
            return new Response("");
          }
          historyReads += 1;
          return json({
            messages: [userRow("Older prompt")],
            turn: olderFailure,
          });
        })
      );
      const { conversation } = session();
      await conversation.load();
      conversation.discardFailedPrompt();
      await conversation.send("New prompt", options);
      expect(historyReads).toBe(2);
      expect(conversation.getSnapshot()).toMatchObject({
        busy: false,
        error: "The connection ended before the turn started.",
        failedPrompt: "New prompt",
      });
    });

    it("does not mistake an earlier identical prompt for a dropped one", async () => {
      let historyReads = 0;
      vi.stubGlobal(
        "fetch",
        vi.fn((input: RequestInfo | URL) => {
          if (String(input).endsWith("/messages/stream")) {
            return new Response("");
          }
          historyReads += 1;
          return json({ messages: [userRow("yes"), replyRow("Done.")] });
        })
      );
      const { conversation } = session();
      await conversation.load();
      await conversation.send("yes", options);
      expect(historyReads).toBe(2);
      expect(conversation.getSnapshot()).toMatchObject({
        error: "The connection ended before the turn started.",
        failedPrompt: "yes",
      });
    });

    it("hands a draft completed while following to the open editor", async () => {
      vi.useFakeTimers();
      const artifact = {
        kind: "hearth.view",
        artifact_id: "view-1",
        definition: { title: "Garage" },
      };
      const finished = [
        userRow("Show the garage"),
        {
          message_id: 2,
          role: "assistant",
          content: "",
          calls: [{ id: "c", name: "compose_view", arguments: "{}" }],
          created_at: "",
        },
        {
          message_id: 3,
          role: "tool",
          content: "ok",
          tool_call_id: "c",
          tool_name: "compose_view",
          artifacts: [artifact],
          created_at: "",
        },
      ];
      let historyReads = 0;
      vi.stubGlobal(
        "fetch",
        vi.fn((input: RequestInfo | URL) => {
          if (String(input).endsWith("/messages/stream")) {
            return new Response("");
          }
          historyReads += 1;
          if (historyReads === 1) {
            return json({ messages: [] });
          }
          return json(
            historyReads === 2
              ? { messages: [userRow("Show the garage")], turn: running }
              : { messages: finished }
          );
        })
      );
      const { conversation } = session();
      const presented = vi.fn<(id: string, draftVersion: number) => void>();
      conversation.subscribeArtifacts((value, draftVersion) =>
        presented(value.artifact.artifact_id, draftVersion)
      );
      await conversation.load();
      const sending = conversation.send("Show the garage", {
        ...options,
        context: {
          definition: {
            schema_version: 1,
            catalog_version: "hearth.dashboard/v1",
            title: "Home",
            spec: {
              root: "heading",
              elements: {
                heading: { type: "Heading", props: { text: "Home" } },
              },
            },
          },
        },
        draftVersion: 3,
      });
      await vi.advanceTimersByTimeAsync(FOLLOW_INTERVAL_MS);
      await sending;
      expect(presented).toHaveBeenCalledExactlyOnceWith("view-1", 3);
    });

    it("finds a dropped prompt even when another client's prompt follows it", async () => {
      let historyReads = 0;
      vi.stubGlobal(
        "fetch",
        vi.fn((input: RequestInfo | URL) => {
          if (String(input).endsWith("/messages/stream")) {
            return new Response("");
          }
          historyReads += 1;
          return json({
            messages:
              historyReads === 1
                ? []
                : [
                    userRow("Which sensors?"),
                    replyRow("Two."),
                    { ...userRow("Another tab's question"), message_id: 3 },
                    { ...replyRow("Another answer"), message_id: 4 },
                  ],
          });
        })
      );
      const { conversation } = session();
      await conversation.load();
      await conversation.send("Which sensors?", options);
      expect(conversation.getSnapshot()).toMatchObject({
        busy: false,
        error: "",
        failedPrompt: "",
      });
    });
  });
});
