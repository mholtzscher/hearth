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
    const draft = newSequenceDraft();
    draft.stages[0].test.operandText = "1.";
    const moved = moveStage(draft, 0, 1);
    expect(moved.stages[1]).toBe(draft.stages[0]);
    expect(moved.stages[1].test.operandText).toBe("1.");
    expect(moveStage(moved, 1, 2)).toBe(moved);
  });

  it("keeps two to eight independently keyed stages", () => {
    const draft = newSequenceDraft();
    expect(draft.stages).toHaveLength(2);
    expect(removeStage(draft, 0)).toBe(draft);
    let full = draft;
    for (let i = 0; i < 7; i += 1) {
      full = addStage(full);
    }
    expect(full.stages).toHaveLength(8);
    expect(new Set(full.stages.map((stage) => stage.key)).size).toBe(8);
    expect(removeStage(full, 0).stages[0]).toBe(draft.stages[1]);
  });
});
