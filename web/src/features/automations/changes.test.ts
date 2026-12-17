import { describe, expect, it } from "vitest";

import cases from "../../../../contracts/automations/v1/changes.json";
import { applyChanges } from "./changes";
import { readAutomationDocument } from "./document";

describe("apply changes", () => {
  it.each(cases.filter((entry) => entry.expect.error))(
    "$name",
    ({ base, changes, expect: expected }) => {
      const result = applyChanges(
        readAutomationDocument(JSON.stringify(base)),
        changes
      );
      const { error } = expected;
      if (!error) {
        throw new Error("Expected a failing fixture");
      }
      expect(result.outcomes[error.change]).toMatchObject({
        applied: false,
        code: error.code,
      });
    }
  );

  it.each(cases.filter((entry) => entry.expect.definition))(
    "$name",
    ({ base, changes, expect: expected }) => {
      const result = applyChanges(
        readAutomationDocument(JSON.stringify(base)),
        changes
      );
      expect(result.outcomes.every((outcome) => outcome.applied)).toBeTruthy();
      expect(result.document.definition).toStrictEqual(expected.definition);
    }
  );

  it("retains untouched source and continues after a missing step and an invalid edit", () => {
    const source =
      '{"name":"Test", "enabled":false, "variables":{ "large":9007199254740993 }, "triggers":[], "steps":[ { "id":"a","kind":"delay","duration_ms":10 } ]}';
    const result = applyChanges(readAutomationDocument(source), [
      { op: "remove", target: "step:gone" },
      { op: "remove", target: "step:a" },
      { op: "set", target: "step:a", pointer: "/duration_ms", value: 30 },
    ]);
    expect(result.outcomes.map((item) => item.applied)).toStrictEqual([
      false,
      false,
      true,
    ]);
    expect(result.document.source).toBe(source.replace(":10", ":30"));
  });
});
