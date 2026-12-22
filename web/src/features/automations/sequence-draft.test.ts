// @vitest-environment node
import { describe, expect, it } from "vitest";

import {
  addStage,
  moveStage,
  newSequenceDraft,
  removeStage,
} from "./sequence-draft";

describe("sequence stages", () => {
  it("keeps incomplete values and stage identity across moves", () => {
    const draft = addStage(newSequenceDraft());
    draft.stages[0].test.operandText = "1.";
    const moved = moveStage(draft, 0, 1);
    expect(moved.stages[1]).toBe(draft.stages[0]);
    expect(moved.stages[1].test.operandText).toBe("1.");
    expect(moveStage(moved, 1, 2)).toBe(moved);
  });

  it("clears the window when removing the penultimate stage", () => {
    const draft = addStage(newSequenceDraft());
    draft.within = { amount: "1", unit: "hours" };
    const single = removeStage(draft, 1);
    expect(single).not.toHaveProperty("within");
    expect(addStage(single)).not.toHaveProperty("within");
  });

  it("keeps one to eight independently keyed stages", () => {
    const draft = newSequenceDraft();
    expect(draft.stages).toHaveLength(1);
    expect(removeStage(draft, 0)).toBe(draft);
    let full = draft;
    for (let i = 0; i < 8; i += 1) {
      full = addStage(full);
    }
    expect(full.stages).toHaveLength(8);
    expect(new Set(full.stages.map((stage) => stage.key)).size).toBe(8);
    expect(removeStage(full, 0).stages[0]).toBe(full.stages[1]);
  });
});
