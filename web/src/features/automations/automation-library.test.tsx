import { describe, expect, it } from "vitest";

import { triggerLine } from "./automation-library";

describe(triggerLine, () => {
  it("keeps stage order and missing IDs when exact predicates need inspection", () => {
    const stages = ["ent_door", "ent_missing", "ent_door"].map((id) => ({
      kind: "held_state" as const,
      entity_id: id,
      comparisons: [
        { value_pointer: "", operator: "eq" as const, operand: true },
      ],
      for_seconds: 5,
    }));
    expect(
      triggerLine(
        [{ kind: "sequence", id: "arrival", stages }],
        { entity: () => {}, destinationName: () => {} },
        (id) => (id === "ent_door" ? "Door" : undefined)
      )
    ).toBe("Door, then ent_missing, then Door");
  });
});
