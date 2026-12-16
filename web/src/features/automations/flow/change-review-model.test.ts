// @vitest-environment node
import { describe, expect, it } from "vitest";

import { fixtureEntity, entityId } from "../../../../.storybook/fixtures";
import { readAutomationDocument } from "../document";
import { reviewChanges } from "./change-review-model";
import { flowSummaries } from "./flow-summaries";

describe("review labels", () => {
  it("reviews card wording and keeps field changes the card does not show", () => {
    const words = flowSummaries({
      entities: [
        fixtureEntity(1, {
          id: entityId(1),
          name: "Brightness",
          type: "hearth.brightness/v1",
        }),
      ],
      devices: [],
      destinations: [],
      automations: [],
      automationsLoaded: true,
    });
    const base = readAutomationDocument(
      JSON.stringify({
        name: "Lights",
        enabled: false,
        triggers: [{ kind: "cron", id: "night", expression: "30 22 * * *" }],
        steps: [
          {
            kind: "command",
            id: "level",
            entity_id: entityId(1),
            operation: "set",
            parameters: { value: 40 },
          },
          {
            kind: "function",
            id: "call",
            function_key: "adjust",
            adapter_id: "example",
            contract_fingerprint: `sha256-v1:${"a".repeat(64)}`,
            arguments: { level: 1 },
          },
        ],
      })
    );
    const result = reviewChanges(
      base,
      {
        kind: "hearth.automation_changes",
        schema_version: 1,
        artifact_id: "aart_019a5b00-0000-7000-8000-000000000002",
        base: { mode: "create", definition_sha256: "0".repeat(64) },
        summary: "Change evening lights",
        definition_json: base.source,
        changes: [
          {
            op: "set",
            target: "trigger:night",
            pointer: "/expression",
            value: "0 23 * * *",
          },
          {
            op: "set",
            target: "step:level",
            pointer: "/parameters/value",
            value: 25,
          },
          {
            op: "set",
            target: "step:call",
            pointer: "/arguments/level",
            value: 2,
          },
        ],
      },
      new Set(),
      words
    );
    expect(result.rows.map((row) => row.label)).toStrictEqual([
      "When: Every day at 10:30 PM → Every day at 11:00 PM",
      "Brightness: 40% → 25%",
      "Call adjust · level: 1 → 2",
    ]);
  });
});
