// @vitest-environment node
import { describe, expect, it } from "vitest";

import type { AgentMessage, Artifact } from "../../api/agent";
import {
  emptyTurn,
  groupReplies,
  pendingArtifactCalls,
  projectHistory,
  reduceTurn,
} from "./runtime";

const row = (
  message_id: number,
  role: string,
  values: Partial<AgentMessage> = {}
): AgentMessage => ({
  message_id,
  role,
  content: "",
  created_at: "",
  ...values,
});
const artifact: Artifact = {
  kind: "hearth.view",
  artifact_id: "view-1",
  definition: { future: true },
};
const activity = (id: string) => ({
  key: id,
  id,
  name: "get_device",
  arguments: "{}",
});

describe("conversation projections", () => {
  it.each(["compose_view", "present_view"])(
    "tracks pending and committed %s views without treating a rejection as an artifact",
    (name) => {
      let live = reduceTurn(
        emptyTurn(),
        { type: "tool.preparing", call_id: "view", name },
        "turn",
        null
      );
      expect(pendingArtifactCalls(live)).toStrictEqual([
        { id: "view:view:0", kind: "view" },
      ]);
      live = reduceTurn(
        live,
        { type: "tool.started", call_id: "view", name, arguments: "{}" },
        "turn",
        null
      );
      expect(pendingArtifactCalls(live)).toHaveLength(1);
      live = reduceTurn(
        live,
        { type: "tool.finished", call_id: "view", result: "rejected" },
        "turn",
        null
      );
      expect(pendingArtifactCalls(live)).toStrictEqual([]);
      expect(live.artifacts).toStrictEqual([]);
      const presented = reduceTurn(
        emptyTurn(),
        { type: "view.presented", call_id: "view", artifact },
        "turn",
        null
      );
      expect(presented.artifacts).toStrictEqual([{ artifact, base: null }]);
    }
  );

  it("keeps mixed historical tool names and resets reused call occurrences per user turn", () => {
    const nextView = { ...artifact, artifact_id: "view-2" };
    const thirdView = { ...artifact, artifact_id: "view-3" };
    const items = projectHistory([
      row(1, "user"),
      row(2, "assistant", {
        calls: [
          { id: "same", name: "present_view", arguments: '{"old":true}' },
        ],
      }),
      row(3, "tool", {
        tool_call_id: "same",
        tool_name: "present_view",
        content: "old result",
        artifacts: [artifact],
      }),
      row(4, "assistant", {
        calls: [
          { id: "same", name: "compose_view", arguments: '{"mode":"create"}' },
        ],
      }),
      row(5, "tool", {
        tool_call_id: "same",
        tool_name: "compose_view",
        content: "new result",
        artifacts: [nextView],
      }),
      row(6, "user"),
      row(7, "assistant", {
        calls: [
          { id: "same", name: "compose_view", arguments: '{"mode":"edit"}' },
        ],
      }),
      row(8, "tool", {
        tool_call_id: "same",
        tool_name: "compose_view",
        content: "edit result",
        artifacts: [thirdView],
      }),
    ]);
    expect(items[1].activities[0]).toMatchObject({
      name: "present_view",
      arguments: '{"old":true}',
      result: "old result",
      presentationKey: "view:same:0",
    });
    expect(items[2].artifacts[0]).toMatchObject({
      artifact: nextView,
      presentationKey: "view:same:1",
    });
    expect(items[4].artifacts[0]).toMatchObject({
      artifact: thirdView,
      presentationKey: "view:same:0",
    });
  });

  it.each(["compose_view", "present_view"])(
    "retains %s call identity and artifact in committed history",
    (name) => {
      const items = projectHistory([
        row(1, "user"),
        row(2, "assistant", {
          calls: [{ id: "call-1", name, arguments: "{}" }],
        }),
        row(3, "tool", {
          tool_call_id: "call-1",
          tool_name: name,
          content: "view",
          artifacts: [artifact],
        }),
      ]);
      expect(items[1].activities[0]).toMatchObject({
        id: "call-1",
        name,
        result: "view",
      });
      expect(items[1].artifacts).toStrictEqual([
        { artifact, base: null, presentationKey: "view:call-1:0" },
      ]);
    }
  );

  it("keeps the Question a stored message answers", () => {
    const answer = { call_id: "ask-1", selected: ["lamps"] };
    const [answered, plain] = projectHistory([
      row(4, "user", { content: "Lamps only", answer }),
      row(6, "user", { content: "Thanks" }),
    ]);
    expect(answered?.answer).toStrictEqual(answer);
    expect(plain).not.toHaveProperty("answer");
  });

  it("groups consecutive assistant messages into one reply per user turn", () => {
    const replies = groupReplies([
      { id: "u1", role: "user", text: "temps", activities: [], artifacts: [] },
      {
        id: "a1",
        role: "assistant",
        text: "",
        activities: [activity("c1")],
        artifacts: [],
      },
      {
        id: "a2",
        role: "assistant",
        text: "Checking.",
        activities: [activity("c2")],
        artifacts: [{ artifact, base: null }],
      },
      {
        id: "a3",
        role: "assistant",
        text: "Done.",
        activities: [],
        artifacts: [],
      },
      { id: "u2", role: "user", text: "again", activities: [], artifacts: [] },
      {
        id: "a4",
        role: "assistant",
        text: "Sure.",
        activities: [],
        artifacts: [],
      },
    ]);
    expect(replies.map((reply) => reply.id)).toStrictEqual([
      "u1",
      "a1",
      "u2",
      "a4",
    ]);
    expect(replies[1]).toMatchObject({
      text: "Done.",
      activities: [activity("c1"), activity("c2")],
      artifacts: [{ artifact, base: null }],
    });
  });

  it("renders a visual-only terminal reply without resurrecting tool-call preambles after reload", () => {
    const replies = groupReplies(
      projectHistory([
        row(1, "user", { content: "Show temperatures" }),
        row(2, "assistant", {
          content: "I'll look up the sensors.",
          calls: [{ id: "read", name: "list_entities", arguments: "{}" }],
        }),
        row(3, "tool", { tool_call_id: "read", content: "sensors" }),
        row(4, "assistant", {
          content: "Here are the temperatures.",
          tool_calls: ["present_view"],
        }),
        row(5, "tool", {
          tool_name: "present_view",
          content: "view",
          artifacts: [artifact],
        }),
        row(6, "assistant"),
      ])
    );
    expect(replies).toHaveLength(2);
    expect(replies[1].text).toBe("");
    expect(replies[1].artifacts).toStrictEqual([{ artifact, base: null }]);
    expect(replies[1].activities.map((call) => call.result)).toStrictEqual([
      "sensors",
      "view",
    ]);
  });

  it("matches parallel results by native ID in their assistant batch and retains the user's base", () => {
    const items = projectHistory([
      row(1, "user", {
        content: "change this",
        view_context: {
          definition: {},
          source_dashboard_id: "dash-1",
          source_revision: 2,
        },
      }),
      row(2, "assistant", {
        calls: [
          { id: "same", name: "present_view", arguments: "{}" },
          { id: "other", name: "present_view", arguments: "{}" },
        ],
      }),
      row(3, "tool", {
        tool_call_id: "other",
        content: "second",
        artifacts: [artifact],
      }),
      row(4, "tool", {
        tool_call_id: "same",
        content: "first",
        artifacts: [artifact],
      }),
      row(5, "user", { content: "again" }),
      row(6, "assistant", {
        calls: [{ id: "same", name: "inspect", arguments: "{}" }],
      }),
      row(7, "tool", { tool_call_id: "same", content: "new turn" }),
    ]);
    expect(items[1].activities.map((call) => call.result)).toStrictEqual([
      "first",
      "second",
    ]);
    expect(items[1].artifacts).toStrictEqual([
      {
        artifact,
        base: { dashboard_id: "dash-1", revision: 2 },
        presentationKey: "view:other:0",
      },
    ]);
    expect(items[3].activities[0].result).toBe("new turn");
  });

  it("leaves missing tool results incomplete and deduplicates streamed artifacts", () => {
    const history = projectHistory([
      row(1, "assistant", {
        calls: [{ id: "x", name: "read", arguments: "{}" }],
      }),
    ]);
    expect(history[0].activities[0].result).toBeUndefined();
    let live = reduceTurn(
      emptyTurn(),
      { type: "tool.started", call_id: "x", name: "read" },
      "request-1",
      null
    );
    live = reduceTurn(
      live,
      { type: "view.presented", call_id: "x", artifact },
      "request-1",
      null
    );
    live = reduceTurn(
      live,
      { type: "view.presented", call_id: "x", artifact },
      "request-1",
      null
    );
    live = reduceTurn(
      live,
      { type: "turn.failed", error: "failed" },
      "request-1",
      null
    );
    expect(live.artifacts).toHaveLength(1);
    expect(live.activities[0].key).toBe("request-1:x:0");
    expect(live.failed).toBe("failed");
  });

  it("does not update an earlier call when a later batch reuses its native ID", () => {
    let live = reduceTurn(
      emptyTurn(),
      { type: "tool.started", call_id: "same", name: "read" },
      "request",
      null
    );
    live = reduceTurn(
      live,
      { type: "tool.finished", call_id: "same", result: "first" },
      "request",
      null
    );
    live = reduceTurn(
      live,
      { type: "tool.started", call_id: "same", name: "read" },
      "request",
      null
    );
    live = reduceTurn(
      live,
      { type: "tool.finished", call_id: "same", result: "second" },
      "request",
      null
    );
    expect(live.activities.map((item) => item.result)).toStrictEqual([
      "first",
      "second",
    ]);
    expect(live.activities.map((item) => item.key)).toStrictEqual([
      "request:same:0",
      "request:same:1",
    ]);
  });

  it.each(["compose_view", "present_view"])(
    "pairs each reused %s call with its own placeholder in live and stored replies",
    (name) => {
      const nextView = { ...artifact, artifact_id: "view-2" };
      const tool = { call_id: "same", name };
      const result = '{"kind":"hearth.view"}';
      let live = emptyTurn();
      const pendingIds: string[] = [];
      for (const view of [artifact, nextView]) {
        live = reduceTurn(
          live,
          { type: "tool.preparing", ...tool },
          "run",
          null
        );
        const pending = pendingArtifactCalls(live);
        expect(pending).toHaveLength(1);
        pendingIds.push(pending[0].id);
        live = reduceTurn(live, { type: "tool.started", ...tool }, "run", null);
        expect(pendingArtifactCalls(live)).toStrictEqual(pending);
        live = reduceTurn(
          live,
          { type: "tool.finished", ...tool, result },
          "run",
          null
        );
        expect(pendingArtifactCalls(live)).toStrictEqual(pending);
        live = reduceTurn(
          live,
          { type: "view.presented", ...tool, artifact: view },
          "run",
          null
        );
        expect(pendingArtifactCalls(live)).toStrictEqual([]);
      }
      expect(new Set(pendingIds).size).toBe(2);
      expect(pendingIds).toStrictEqual(["view:same:0", "view:same:1"]);
      expect(live.activities.map((call) => call.key)).toStrictEqual([
        "run:same:0",
        "run:same:1",
      ]);
      const replies = groupReplies(
        projectHistory(
          [artifact, nextView].flatMap((view, index) => [
            row(index * 2 + 1, "assistant", {
              calls: [{ id: tool.call_id, name: tool.name, arguments: "{}" }],
            }),
            row(index * 2 + 2, "tool", {
              tool_call_id: tool.call_id,
              content: result,
              artifacts: [view],
            }),
          ])
        )
      );
      expect(live.artifacts).toMatchObject([
        { artifact, presentationKey: pendingIds[0] },
        { artifact: nextView, presentationKey: pendingIds[1] },
      ]);
      expect(replies[0].artifacts).toStrictEqual(live.artifacts);
    }
  );

  it("pairs legacy name-only batches locally without treating synthetic IDs as global", () => {
    const items = projectHistory([
      row(1, "user"),
      row(2, "assistant", { tool_calls: ["read", "read"] }),
      row(3, "tool", {
        tool_call_id: "call-1",
        tool_name: "read",
        content: "first",
      }),
      row(4, "tool", {
        tool_call_id: "call-2",
        tool_name: "read",
        content: "second",
      }),
      row(5, "user"),
      row(6, "assistant", { tool_calls: ["read"] }),
      row(7, "tool", {
        tool_call_id: "call-1",
        tool_name: "read",
        content: "another turn",
      }),
    ]);
    expect(items[1].activities.map((call) => call.result)).toStrictEqual([
      "first",
      "second",
    ]);
    expect(items[3].activities[0].result).toBe("another turn");
  });
});
