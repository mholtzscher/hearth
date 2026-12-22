import { editJsonSource, jsonSourceAt } from "../../api/automation-json";
import type { AutomationTrigger } from "../../api/types";
import type { FlowFacts } from "./flow/flow-facts";
import { hasReadings } from "./reading-values";
import {
  availableEntity,
  invalid,
  patchPredicate,
  predicateAt,
  predicateError,
  resolveSource,
  supportedPredicate,
} from "./trigger-draft-fields";
import type {
  Invalid,
  PredicateDraft,
  Selection,
} from "./trigger-draft-fields";

const digits = /^\d+$/u;
const units = { days: 86_400, hours: 3600, minutes: 60, seconds: 1 };
export type DurationUnit = keyof typeof units;

export const durationSeconds = (amount: string, unit: DurationUnit) => {
  if (!digits.test(amount)) {
    return;
  }
  const seconds = Number(amount) * units[unit];
  return seconds >= 1 && seconds <= 2_592_000 ? seconds : undefined;
};

export const durationParts = (seconds: number) => {
  const unit =
    (Object.keys(units) as DurationUnit[]).find(
      (key) => seconds % units[key] === 0
    ) ?? "seconds";
  return { amount: String(seconds / units[unit]), unit };
};

export const convertDuration = (
  amount: string,
  from: DurationUnit,
  to: DurationUnit
): string | undefined => {
  if (!amount) {
    return "";
  }
  const seconds = durationSeconds(amount, from);
  if (seconds !== undefined && seconds % units[to] === 0) {
    return String(seconds / units[to]);
  }
};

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

export const openSequence = (
  trigger: Extract<AutomationTrigger, { kind: "sequence" }>,
  source: string,
  facts: FlowFacts
): SequenceDraft | undefined => {
  const draft: SequenceDraft = { kind: "sequence", stages: [] };
  if (trigger.within_seconds !== undefined) {
    if (!digits.test(jsonSourceAt(source, ["within_seconds"]))) {
      return;
    }
    draft.within = durationParts(trigger.within_seconds);
  }
  for (const [index, stage] of trigger.stages.entries()) {
    const entity = availableEntity(facts, stage.entity_id);
    const raw = jsonSourceAt(source, ["stages", index]);
    const tests = stage.comparisons.map((comparison, i) =>
      predicateAt(raw, "comparisons", i, comparison)
    );
    if (
      !entity ||
      !hasReadings(entity) ||
      !digits.test(jsonSourceAt(raw, ["for_seconds"])) ||
      !tests.every((test) => supportedPredicate(entity, test))
    ) {
      return;
    }
    draft.stages.push({
      ...newSequenceStage(),
      originalSource: raw,
      entityId: entity.id,
      deviceId: entity.device_id,
      ...durationParts(stage.for_seconds),
      test: tests[0],
      additionalTests: tests.slice(1),
    });
  }
  return draft;
};

const originalComparisons = (source?: string): string[] => {
  if (!source) {
    return [];
  }
  const { comparisons }: { comparisons: unknown[] } = JSON.parse(source);
  return comparisons.map((_, i) => jsonSourceAt(source, ["comparisons", i]));
};

const stageSource = (
  stage: SequenceStageDraft,
  facts: FlowFacts
): string | Invalid => {
  const entity = resolveSource(stage, facts);
  if ("ok" in entity) {
    return entity;
  }
  const tests = [stage.test, ...stage.additionalTests];
  if (tests.length > 8) {
    return invalid("comparisons", "Use at most 8 comparisons.");
  }
  const originals = originalComparisons(stage.originalSource);
  const comparisons: string[] = [];
  for (const [i, test] of tests.entries()) {
    const error = predicateError(entity, test);
    if (error) {
      return invalid(`comparisons[${i}].${error.field}`, error.message);
    }
    comparisons.push(patchPredicate(originals[i], test));
  }
  const seconds = durationSeconds(stage.amount, stage.unit);
  if (seconds === undefined) {
    return invalid(
      "amount",
      "Enter a whole duration from 1 second to 30 days."
    );
  }
  let base = stage.originalSource ?? "{}";
  base = editJsonSource(base, ["entity_id"], JSON.stringify(entity.id));
  base = editJsonSource(base, ["for_seconds"], String(seconds));
  return editJsonSource(base, ["comparisons"], `[${comparisons.join(",")}]`);
};

export const sequenceSource = (
  draft: SequenceDraft,
  facts: FlowFacts,
  source: string
): string | Invalid => {
  if (draft.stages.length < 1 || draft.stages.length > 8) {
    return invalid("stages", "Use 1 to 8 stages.");
  }
  if (draft.stages.length === 1 && draft.within) {
    return invalid("within", "A window requires at least two stages.");
  }
  const stages: string[] = [];
  for (const [index, stage] of draft.stages.entries()) {
    const result = stageSource(stage, facts);
    if (typeof result !== "string") {
      return invalid(
        `stages[${index}].${result.field}`,
        `Stage ${index + 1}: ${result.message}`
      );
    }
    stages.push(result);
  }
  const next = editJsonSource(source, ["stages"], `[${stages.join(",")}]`);
  if (!draft.within) {
    return "within_seconds" in JSON.parse(source)
      ? editJsonSource(next, ["within_seconds"], undefined)
      : next;
  }
  const seconds = durationSeconds(draft.within.amount, draft.within.unit);
  return seconds === undefined
    ? invalid("within", "Enter a whole window from 1 second to 30 days.")
    : editJsonSource(next, ["within_seconds"], String(seconds));
};
