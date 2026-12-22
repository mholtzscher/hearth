import type { DurationUnit, PredicateDraft, Selection } from "./trigger-draft";

export interface SequenceStageDraft extends Selection {
  kind: "stage";
  test: PredicateDraft;
  amount: string;
  unit: DurationUnit;
  /** Travels with a moved stage so equivalent operands keep their exact spelling. */
  originalSource?: string;
  key: string;
  additionalTests: PredicateDraft[];
}

export interface SequenceDraft {
  kind: "sequence";
  stages: SequenceStageDraft[];
  within?: { amount: string; unit: DurationUnit };
}

// Keys only identify editor rows for the lifetime of this page.
let nextStageKey = 0;

export const newSequenceStage = (): SequenceStageDraft => {
  nextStageKey += 1;
  return {
    key: `stage-${nextStageKey}`,
    kind: "stage",
    test: {},
    additionalTests: [],
    amount: "",
    unit: "seconds",
  };
};

export const newSequenceDraft = (): SequenceDraft => ({
  kind: "sequence",
  stages: [newSequenceStage()],
});

export const addStage = (draft: SequenceDraft): SequenceDraft =>
  draft.stages.length >= 8
    ? draft
    : { ...draft, stages: [...draft.stages, newSequenceStage()] };

export const removeStage = (
  draft: SequenceDraft,
  index: number
): SequenceDraft => {
  if (draft.stages.length <= 1 || !draft.stages[index]) {
    return draft;
  }
  const stages = draft.stages.filter((_, i) => i !== index);
  return stages.length === 1
    ? { kind: "sequence", stages }
    : { ...draft, stages };
};

export const moveStage = (
  draft: SequenceDraft,
  from: number,
  to: number
): SequenceDraft => {
  const stages = [...draft.stages];
  if (!(stages[from] && stages[to])) {
    return draft;
  }
  const [stage] = stages.splice(from, 1);
  stages.splice(to, 0, stage);
  return { ...draft, stages };
};
