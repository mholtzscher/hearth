// @vitest-environment node
import { describe, expect, it } from "vitest";

import { fixtureEntity } from "../../../.storybook/fixtures";
import { readAutomationDocument } from "./document";
import { draftChanges } from "./draft-changes";
import { graphStartId } from "./graph/graph-model";

const wait = { id: "wait", kind: "delay", duration_ms: 1000 };
const branch = {
  id: "path",
  conditions: { id: "test", kind: "expression", expr: "true" },
  steps: [wait],
};
const choose = { id: "choose", kind: "choose", branches: [branch] };
const definition = {
  name: "Lights",
  enabled: false,
  triggers: [{ kind: "cron", id: "night", expression: "30 22 * * *" }],
  steps: [choose],
};
const base = readAutomationDocument(JSON.stringify(definition));

describe("draft changes", () => {
  it("lists only changed nodes, including branch names and removed triggers", () => {
    const edited = readAutomationDocument(
      JSON.stringify({
        ...definition,
        triggers: [],
        enabled: true,
        steps: [
          {
            ...choose,
            branches: [
              {
                ...branch,
                conditions: { ...branch.conditions, expr: "false" },
              },
            ],
            default: [{ ...wait, id: "extra" }],
          },
        ],
      })
    );
    const diff = draftChanges(base, edited);
    expect(diff.rows.map(({ label, next }) => [label, next])).toStrictEqual([
      ["Trigger · Every day at 10:30 PM", undefined],
      ["Automatic Runs · Off", "On"],
      ["Path 1 · true", "false"],
      ["Wait (Otherwise) · 1 second", undefined],
    ]);
    expect(diff.marks.get(graphStartId)).toBe("Changed");
    expect(diff.branches.get("branch:choose/path")).toBe("Changed");
    expect(diff.marks.get("extra")).toBe("Added");
  });

  it("interleaves removed steps with edits, using household names and hidden field labels", () => {
    const message = {
      id: "note",
      kind: "notification",
      title: "Home",
      message: "Closed",
      destination_id: "ndst_019a5b00-0000-7000-8000-000000000001",
    };
    const light = {
      id: "dim",
      kind: "command",
      entity_id: "private-light",
      operation: "set",
      parameters: { value: 40 },
    };
    const saved = readAutomationDocument(
      JSON.stringify({ ...definition, steps: [light, wait, message] })
    );
    const current = readAutomationDocument(
      JSON.stringify({
        ...definition,
        name: "Evening",
        triggers: [{ ...definition.triggers[0], expression: "0 23 * * *" }],
        steps: [
          { ...light, parameters: { value: 25 } },
          { ...message, title: "Away" },
          { ...message, id: "new" },
        ],
      })
    );
    const facts = {
      entities: [
        fixtureEntity(1, {
          id: "private-light",
          name: "Living room color light",
          type: "hearth.brightness/v1",
        }),
      ],
      devices: [],
      destinations: [],
      automations: [],
      automationsLoaded: true,
    };
    expect(
      draftChanges(saved, current, facts).rows.map(({ kind, label, next }) => [
        kind,
        label,
        next,
      ])
    ).toStrictEqual([
      ["Changed", "When · Every day at 10:30 PM", "Every day at 11:00 PM"],
      ["Changed", "Name · Lights", "Evening"],
      ["Changed", "Brightness (Living room color light) · 40%", "25%"],
      ["Removed", "Wait · 1 second", undefined],
      ["Changed", "Message · title changed", undefined],
      ["Added", 'Message · "Closed"', undefined],
    ]);
    expect(
      draftChanges(saved, current)
        .rows.flatMap(({ label, next }) => [label, next])
        .join(" ")
    ).not.toContain("private-");
  });

  it("marks the whole new flow and clears marks against a saved baseline", () => {
    const diff = draftChanges(null, base);
    expect([...diff.marks.values()]).toStrictEqual(["Added", "Added", "Added"]);
    expect(diff.branches.get("branch:choose/path")).toBe("Added");
    expect(draftChanges(base, base).rows).toStrictEqual([]);
  });
});
