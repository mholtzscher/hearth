import type { Entity } from "../../api/types";
import { Button } from "../../components/button";
import { Checkbox } from "../../components/checkbox";
import type { FlowFacts } from "./flow/flow-facts";
import { hint } from "./reading-fields";
import { addStage, moveStage, removeStage } from "./sequence-draft";
import type { SequenceDraft, SequenceStageDraft } from "./sequence-draft";
import { Comparisons } from "./trigger-advanced";
import {
  DeviceFields,
  DurationFields,
  TimingDetails,
} from "./trigger-device-fields";

const stageComparisons = (
  stage: SequenceStageDraft,
  change: (next: SequenceStageDraft) => void
) =>
  function renderStageComparisons(entity: Entity) {
    return (
      <Comparisons
        label="Current reading"
        entity={entity}
        required
        items={[stage.test, ...stage.additionalTests].map((test, key) => ({
          key,
          test,
          edited: true,
        }))}
        change={([first, ...rest]) =>
          change({
            ...stage,
            test: first.test,
            additionalTests: rest.map((row) => row.test),
          })
        }
      />
    );
  };

export const SequenceEditor = ({
  facts,
  value,
  onChange,
}: {
  facts: FlowFacts;
  value: SequenceDraft;
  onChange: (next: SequenceDraft) => void;
}) => {
  const { stages, within } = value;
  const multiple = stages.length > 1;
  const update = (index: number, next: SequenceStageDraft) =>
    onChange({ ...value, stages: stages.with(index, next) });

  return (
    <>
      <p className={hint}>
        {multiple
          ? "Complete the stages in order. Each stage needs a new matching report after the previous stage finishes."
          : "Choose a reading and how long it must stay matched. Add another stage to require a second reading."}{" "}
        All comparisons must match the same report.
      </p>
      {stages.map((stage, index) => (
        <fieldset
          className="grid min-w-0 grid-cols-1 gap-3 border-t pt-2"
          key={stage.key}
        >
          <legend className="text-label font-semibold">
            Stage {index + 1}
          </legend>
          {multiple && (
            <div className="flex flex-wrap gap-1">
              <Button
                variant="ghost"
                size="touch"
                disabled={index === 0}
                onClick={() => onChange(moveStage(value, index, index - 1))}
              >
                Move up
              </Button>
              <Button
                variant="ghost"
                size="touch"
                disabled={index === stages.length - 1}
                onClick={() => onChange(moveStage(value, index, index + 1))}
              >
                Move down
              </Button>
              <Button
                variant="ghost"
                size="touch"
                onClick={() => onChange(removeStage(value, index))}
              >
                Remove stage
              </Button>
            </div>
          )}
          <DeviceFields
            facts={facts}
            value={stage}
            onChange={(next) => {
              if (next.kind === "stage") {
                update(index, next);
              }
            }}
            stageFields={stageComparisons(stage, (next) => update(index, next))}
          />
          <DurationFields
            value={stage}
            onChange={(duration) => update(index, { ...stage, ...duration })}
          />
        </fieldset>
      ))}
      <Button
        variant="outline"
        size="touch"
        disabled={stages.length >= 8}
        onClick={() => onChange(addStage(value))}
      >
        Add stage
      </Button>
      <TimingDetails />
      {multiple && (
        <fieldset className="grid min-w-0 gap-2 border-t pt-3">
          <legend className="text-label font-semibold">Sequence timeout</legend>
          <label className="text-label flex min-h-9 items-center gap-2 pointer-coarse:min-h-11">
            <Checkbox
              size="auto"
              checked={Boolean(within)}
              onCheckedChange={(checked) =>
                onChange({
                  ...value,
                  within: checked ? { amount: "", unit: "seconds" } : undefined,
                })
              }
            />
            Limit time to finish
          </label>
          <p className={hint}>
            The window starts when stage 1 is confirmed. The final stage must
            finish before it expires. Without a limit, Hearth waits
            indefinitely.
          </p>
          {within && (
            <DurationFields
              value={within}
              onChange={(duration) => onChange({ ...value, within: duration })}
            />
          )}
        </fieldset>
      )}
    </>
  );
};
