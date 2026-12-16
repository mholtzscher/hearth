import { afterEach, describe, expect, it, vi } from "vitest";

import { applyChanges } from "../features/automations/changes";
import { readAutomationDocument } from "../features/automations/document";
import {
  emptyTurn,
  pendingArtifactCalls,
  projectHistory,
  reduceTurn,
} from "../features/conversation/runtime";
import {
  selectedArtifactDraft,
  streamedArtifactDraft,
} from "../features/workspace/artifact-selection";
import {
  artifactSchema,
  automationArtifactSchema,
  automationContextSchema,
  loadHistory,
  streamTurn,
} from "./agent";
import type { TurnEvent } from "./agent";

const id = "aut_019a5b00-0000-7000-8000-000000000001";
const artifactID = "aart_019a5b00-0000-7000-8000-000000000002";
const definition =
  '{"name":"Exact proposal","enabled":false,"triggers":[],"variables":{"n":9007199254740993},"steps":[{"id":"wait","kind":"delay","duration_ms":1000}]}';
const artifact = {
  kind: "hearth.automation",
  artifact_id: artifactID,
  schema_version: 1,
  mode: "replace",
  automation_id: id,
  expected_revision: 3,
  definition_json: definition,
};
const suggestion = {
  kind: "hearth.automation_changes",
  schema_version: 1,
  artifact_id: artifactID,
  base: {
    mode: "replace",
    automation_id: id,
    expected_revision: 3,
    definition_sha256: "a".repeat(64),
  },
  summary: "Wait one second",
  changes: [
    { op: "set", target: "step:wait", pointer: "/duration_ms", value: 1000 },
  ],
  definition_json: definition,
};
describe("Automation artifact conversation flow", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("identifies Automation proposals while their tool call is still being prepared", () => {
    const turn = reduceTurn(
      emptyTurn(),
      {
        type: "tool.preparing",
        call_id: "pending",
        name: "present_automation",
      },
      "scope",
      null
    );
    expect(pendingArtifactCalls(turn)).toStrictEqual([
      { id: "pending", kind: "automation" },
    ]);
  });

  it("rejects mixed variants, invalid revisions/IDs and unknown fields without losing exact definition strings", () => {
    const parsed = automationArtifactSchema.parse(artifact);
    expect(parsed.mode !== "reference" && parsed.definition_json).toBe(
      definition
    );
    for (const invalid of [
      { ...artifact, expected_revision: 0 },
      { ...artifact, automation_id: "name" },
      { ...artifact, mode: "create" },
      { ...artifact, extra: true },
      {
        ...artifact,
        definition_json: definition.replace(
          '"duration_ms":1000',
          '"duration_ms":0'
        ),
      },
    ]) {
      expect(automationArtifactSchema.safeParse(invalid).success).toBeFalsy();
    }
    expect(
      automationContextSchema.safeParse({
        mode: "create",
        definition_json: definition,
      }).success
    ).toBeTruthy();
    expect(
      automationContextSchema.safeParse({
        mode: "create",
        definition_json: definition,
        expected_revision: 1,
      }).success
    ).toBeFalsy();
  });

  it("rejects cross-node and overlapping value bindings at artifact and selected-context admission", () => {
    const duplicate = definition.replace(
      '"steps":[',
      '"steps":[{"id":"wait","kind":"delay","duration_ms":1},'
    );
    const overlapping = definition.replace(
      '"variables":{"n":9007199254740993}',
      '"variables":{"n":9007199254740993},"variables_expr":{"n":"1"}'
    );
    const assignments = definition.replace(
      '"kind":"delay","duration_ms":1000',
      '"kind":"set_variables","assignments":{"n":1},"assignments_expr":{"n":"2"}'
    );
    for (const source of [duplicate, overlapping, assignments]) {
      expect(
        automationArtifactSchema.safeParse({
          ...artifact,
          definition_json: source,
        }).success
      ).toBeFalsy();
      expect(
        automationContextSchema.safeParse({
          mode: "create",
          definition_json: source,
        }).success
      ).toBeFalsy();
    }
  });

  it.each([artifact, suggestion])(
    "sends exact context and projects one $kind across repeated live events",
    async (presented) => {
      let sent = "";
      const event = {
        type: "automation.presented",
        call_id: "call",
        artifact: presented,
      };
      vi.stubGlobal("fetch", (_url: unknown, init: RequestInit) => {
        sent = String(init.body);
        return Promise.resolve(
          new Response(
            `data: ${JSON.stringify(event)}\n\ndata: ${JSON.stringify(event)}\n\ndata: {"type":"turn.finished"}\n\n`
          )
        );
      });
      const events: TurnEvent[] = [];
      await streamTurn(
        "conversation",
        "edit it",
        {
          mode: "replace",
          automation_id: id,
          expected_revision: 3,
          definition_json: definition,
          focus: ["step:wait"],
        },
        (turnEvent) => events.push(turnEvent),
        new AbortController().signal
      );
      expect(JSON.parse(sent)).toStrictEqual({
        text: "edit it",
        automation_context: {
          mode: "replace",
          automation_id: id,
          expected_revision: 3,
          definition_json: definition,
          focus: ["step:wait"],
        },
      });
      let turn = emptyTurn();
      for (const turnEvent of events) {
        turn = reduceTurn(turn, turnEvent, "scope", null);
      }
      expect(
        turn.artifacts.map(({ artifact: received }) => received)
      ).toStrictEqual([presented]);
      const [item] = turn.artifacts;
      const opened = selectedArtifactDraft(
        { artifact: automationArtifactSchema.parse(artifact), base: null },
        null
      );
      expect(opened).toMatchObject({
        mode: "replace",
        pendingProposal: true,
        base: { automation_id: id, revision: 3 },
        document: { source: definition },
      });
      expect(streamedArtifactDraft(item, opened)).toStrictEqual(
        presented.kind === "hearth.automation_changes" ? null : opened
      );
      expect(streamedArtifactDraft(item, null)).toBeNull();
    }
  );

  it("keeps exact scalar, nested and inserted Step values in streamed and stored changes", async () => {
    const exact = "9007199254740993";
    const wire = JSON.stringify({
      ...suggestion,
      changes: [
        {
          op: "set",
          target: "automation",
          pointer: "/variables/n",
          value: "TOKEN",
        },
        {
          op: "set",
          target: "automation",
          pointer: "/variables/data",
          value: { values: ["TOKEN"] },
        },
        {
          op: "insert",
          at: { after: "step:wait" },
          value: {
            id: "set",
            kind: "set_variables",
            assignments: { n: "TOKEN" },
          },
        },
      ],
    }).replaceAll('"TOKEN"', exact);
    vi.stubGlobal("fetch", (url: unknown) =>
      Promise.resolve(
        new Response(
          String(url).endsWith("/stream")
            ? `data: {"type":"automation.presented","call_id":"a","artifact":${wire}}\n\ndata: {"type":"turn.finished"}\n\n`
            : `{"messages":[{"message_id":1,"role":"tool","content":"","created_at":"","artifacts":[${wire}]}]}`
        )
      )
    );
    const events: TurnEvent[] = [];
    await streamTurn(
      "conversation",
      "edit",
      undefined,
      (event) => events.push(event),
      new AbortController().signal
    );
    const history = await loadHistory("conversation");
    for (const received of [
      events[0].artifact,
      history.messages[0].artifacts?.[0],
    ]) {
      if (received?.kind !== "hearth.automation_changes") {
        throw new Error("Missing suggestion");
      }
      const result = applyChanges(
        readAutomationDocument(definition.replace(exact, "1")),
        received.changes
      );
      expect(result.document.source.split(exact)).toHaveLength(4);
    }
  });

  it("rejects malformed proposals", () => {
    for (const invalid of [
      { ...suggestion, extra: true },
      { ...suggestion, changes: [] },
      { ...suggestion, changes: [{ ...suggestion.changes[0], extra: true }] },
      { ...suggestion, definition_json: "{}" },
      { ...suggestion, base: { ...suggestion.base, definition_sha256: "bad" } },
      { ...suggestion, base: { ...suggestion.base, mode: "create" } },
    ]) {
      expect(artifactSchema.safeParse(invalid).success).toBeFalsy();
    }
  });

  it("retains unsupported artifacts without rejecting surrounding conversation rows", async () => {
    const rows = [
      {
        message_id: 1,
        role: "user",
        content: "draft",
        created_at: "",
        automation_context: { mode: "create", definition_json: definition },
      },
      {
        message_id: 2,
        role: "assistant",
        content: "",
        created_at: "",
        calls: [{ id: "call", name: "present_automation", arguments: "{}" }],
      },
      {
        message_id: 3,
        role: "tool",
        content: "exact original",
        created_at: "",
        tool_call_id: "call",
        artifacts: [
          artifact,
          {
            ...suggestion,
            artifact_id: "aart_019a5b00-0000-7000-8000-000000000003",
          },
          { ...artifact, artifact_id: "future", schema_version: 99 },
        ],
      },
    ];
    vi.stubGlobal("fetch", () =>
      Promise.resolve(Response.json({ messages: rows }))
    );
    const loaded = await loadHistory("conversation");
    const history = projectHistory(loaded.messages);
    expect(history[0].context).toStrictEqual(rows[0].automation_context);
    expect(history[1].activities[0].result).toBe("exact original");
    expect(
      history[1].artifacts.map((item) => item.artifact.kind)
    ).toStrictEqual([
      "hearth.automation",
      "hearth.automation_changes",
      "unsupported",
    ]);
  });
});
