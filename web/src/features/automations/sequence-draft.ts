import type {
  DeviceDraft,
  DurationUnit,
  PredicateDraft,
} from "./trigger-draft";

export type SequenceStageDraft = Extract<
  DeviceDraft,
  { kind: "held_state" }
> & {
  key: string;
  additionalTests: PredicateDraft[];
};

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
    kind: "held_state",
    test: {},
    additionalTests: [],
    amount: "",
    unit: "seconds",
  };
};

export const newSequenceDraft = (): SequenceDraft => ({
  kind: "sequence",
  stages: [newSequenceStage(), newSequenceStage()],
});

export const addStage = (draft: SequenceDraft): SequenceDraft =>
  draft.stages.length >= 8
    ? draft
    : { ...draft, stages: [...draft.stages, newSequenceStage()] };

export const removeStage = (
  draft: SequenceDraft,
  index: number
): SequenceDraft =>
  draft.stages.length <= 2
    ? draft
    : { ...draft, stages: draft.stages.filter((_, i) => i !== index) };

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
