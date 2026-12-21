import { useState } from "react";

import { editJsonSource, jsonSourceAt } from "../../api/automation-json";
import type {
  AutomationComparison,
  AutomationTrigger,
  Entity,
} from "../../api/types";
import { Button } from "../../components/button";
import { Checkbox } from "../../components/checkbox";
import { hint } from "./reading-fields";
import { readingsFor, triggerReadings } from "./reading-values";
import { HoldFields, PredicateFields } from "./trigger-device-fields";
import type { Duration } from "./trigger-device-fields";
import {
  durationParts,
  durationSeconds,
  patchPredicate,
  supportedPredicate,
} from "./trigger-draft";
import type { PredicateDraft } from "./trigger-draft";

type ReadingTrigger = Extract<
  AutomationTrigger,
  { kind: "observation" | "held_state" }
>;
type Group = "comparisons" | "previous_comparisons";
type Disposition = "applied" | "unchanged";

interface Row {
  key: number;
  original?: string;
  test: PredicateDraft;
  edited?: boolean;
}

interface Form {
  comparisons: Row[];
  previous_comparisons: Row[];
  dispositions?: Disposition[];
  duration?: Duration;
}

const rows = (source: string, group: Group, values?: AutomationComparison[]) =>
  (values ?? []).map((value, index) => ({
    key: index,
    original: jsonSourceAt(source, [group, index]),
    test: {
      pointer: value.value_pointer,
      operator: value.operator,
      operandSource: jsonSourceAt(source, [group, index, "operand"]),
    },
  }));

const initialForm = (trigger: ReadingTrigger, source: string): Form => ({
  comparisons: rows(source, "comparisons", trigger.comparisons),
  previous_comparisons: rows(
    source,
    "previous_comparisons",
    trigger.kind === "observation" ? trigger.previous_comparisons : undefined
  ),
  dispositions:
    trigger.kind === "observation" ? trigger.dispositions : undefined,
  duration:
    trigger.kind === "held_state"
      ? durationParts(trigger.for_seconds)
      : undefined,
});

const rowSource = ({ original, test, edited }: Row) =>
  original && !edited ? original : patchPredicate(original, test);

const encode = (
  form: Form,
  initial: Form,
  original: string,
  entity: Entity
) => {
  let source = original;
  if (form.dispositions !== initial.dispositions) {
    source = editJsonSource(
      source,
      ["dispositions"],
      JSON.stringify(form.dispositions)
    );
  }
  if (form.duration && form.duration !== initial.duration) {
    const seconds = durationSeconds(form.duration.amount, form.duration.unit);
    if (!seconds) {
      return { error: "Enter a whole duration from 1 second to 30 days." };
    }
    source = editJsonSource(source, ["for_seconds"], String(seconds));
  }
  for (const group of ["comparisons", "previous_comparisons"] as const) {
    const items = form[group];
    if (items === initial[group]) {
      continue;
    }
    if (
      items.some((row) => row.edited && !supportedPredicate(entity, row.test))
    ) {
      return { error: "Complete each comparison with a supported value." };
    }
    if (items.length || initial[group].length) {
      source = editJsonSource(
        source,
        [group],
        items.length ? `[${items.map(rowSource).join(",")}]` : undefined
      );
    }
  }
  return { source };
};

export const Comparisons = ({
  label,
  entity,
  items,
  required,
  change,
}: {
  label: string;
  entity: Entity;
  items: Row[];
  required: boolean;
  change: (next: Row[]) => void;
}) => (
  <section className="grid min-w-0 grid-cols-1 gap-3 border-t pt-3">
    <h3 className="text-label font-semibold">{label}</h3>
    {items.map((row) => {
      const reading = readingsFor(entity).find(
        (item) => item.path === row.test.pointer
      );
      return (
        <div className="grid min-w-0 grid-cols-1 gap-2" key={row.key}>
          {row.edited || supportedPredicate(entity, row.test) ? (
            <PredicateFields
              entity={entity}
              test={row.test}
              onChange={(test) =>
                change(
                  items.map((item) =>
                    item === row ? { ...row, edited: true, test } : item
                  )
                )
              }
            />
          ) : (
            <p className={hint}>
              <code className="wrap-anywhere">
                {row.original} {reading?.quantity?.unit}
              </code>{" "}
              Keep this exact comparison or edit it in Settings.
            </p>
          )}
          {(!required || items.length > 1) && (
            <Button
              variant="ghost"
              size="touch"
              onClick={() => change(items.filter((item) => item !== row))}
            >
              Remove comparison
            </Button>
          )}
        </div>
      );
    })}
    <Button
      variant="outline"
      size="touch"
      disabled={items.length >= 8 || !triggerReadings(entity).length}
      onClick={() =>
        change([
          ...items,
          {
            key: (items.at(-1)?.key ?? -1) + 1,
            test: {},
            edited: true,
          },
        ])
      }
    >
      Add comparison
    </Button>
  </section>
);

const dispositions = [
  { value: "applied", label: "First report or whole State changes" },
  { value: "unchanged", label: "Whole State stays the same" },
] as const;

export const AdvancedFields = ({
  trigger,
  source,
  entity,
  onChange,
}: {
  trigger: ReadingTrigger;
  source: string;
  entity?: Entity;
  onChange: (source: string, error?: string) => void;
}) => {
  const [draft, setDraft] = useState(() => {
    const initial = initialForm(trigger, source);
    return { initial, form: initial };
  });
  if (!entity) {
    return null;
  }
  const { initial, form } = draft;
  const update = (next: Form) => {
    setDraft({ initial, form: next });
    const result = encode(next, initial, source, entity);
    onChange(result.source ?? source, result.error);
  };
  const selected = form.dispositions;
  return (
    <>
      {selected && (
        <fieldset className="text-label grid min-w-0 gap-1">
          <legend className="font-medium">Include reports</legend>
          {dispositions.map(({ value, label }) => (
            <label
              key={value}
              className="flex min-h-9 items-center gap-2 pointer-coarse:min-h-11"
            >
              <Checkbox
                size="auto"
                checked={selected.includes(value)}
                disabled={selected.length === 1 && selected.includes(value)}
                onCheckedChange={(checked) =>
                  update({
                    ...form,
                    dispositions: checked
                      ? [...selected, value]
                      : selected.filter((item) => item !== value),
                  })
                }
              />
              {label}
            </label>
          ))}
        </fieldset>
      )}
      <p className={hint}>All comparisons must match the same report.</p>
      <Comparisons
        label="Current reading"
        items={form.comparisons}
        entity={entity}
        required={trigger.kind === "held_state"}
        change={(comparisons) => update({ ...form, comparisons })}
      />
      {selected && (
        <Comparisons
          label="Previous reading"
          items={form.previous_comparisons}
          entity={entity}
          required={false}
          change={(previous) =>
            update({ ...form, previous_comparisons: previous })
          }
        />
      )}
      {form.duration && (
        <HoldFields
          value={form.duration}
          onChange={(duration) => update({ ...form, duration })}
        />
      )}
    </>
  );
};
