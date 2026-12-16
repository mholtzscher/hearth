// @vitest-environment node
import { describe, expect, it } from "vitest";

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
    const next = readAutomationDocument(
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
    const diff = draftChanges(base, next);
    expect(diff.rows.map((row) => row.label)).toStrictEqual([
      "Changed: Automatic Runs",
      "Changed: Path 1",
      "Added: Wait (Otherwise)",
      "Removed: Trigger",
    ]);
    expect(diff.marks.get(graphStartId)).toBe("Changed");
    expect(diff.branches.get("branch:choose/path")).toBe("Changed");
    expect(diff.marks.get("extra")).toBe("Added");
  });

  it("marks the whole new flow and clears marks against a saved baseline", () => {
    const diff = draftChanges(null, base);
    expect([...diff.marks.values()]).toStrictEqual(["Added", "Added", "Added"]);
    expect(diff.branches.get("branch:choose/path")).toBe("Added");
    expect(draftChanges(base, base).rows).toStrictEqual([]);
  });
});
