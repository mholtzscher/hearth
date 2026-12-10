import { useState } from "react";

import type { JsonPath } from "../../api/automation-json";
import type { AutomationTrigger } from "../../api/types";
import { Button } from "../../components/button";
import { NativeSelect } from "../../components/native-select";
import {
  Field,
  Select,
  StateGuide,
  entityOptions,
  firstEntity,
  q,
} from "./condition-editor";
import type { Context } from "./condition-editor";
import { newDocumentID } from "./document";

const fields = "grid grid-cols-[minmax(0,1fr)] gap-2.5";
const actions = "mt-2.5 flex flex-wrap items-center justify-start gap-3";
const summary =
  "min-h-9 cursor-pointer py-2 focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring focus-visible:outline-offset-3";
const paragraph = "my-[5px] text-label text-muted-foreground";

/** Every Trigger kind this form can author and edit, in menu order. */
const FORM_TRIGGER_KINDS = [
  "cron",
  "observation",
  "entity_event",
  "held_state",
] as const;
type FormTriggerKind = (typeof FORM_TRIGGER_KINDS)[number];
const isFormTriggerKind = (
  kind: AutomationTrigger["kind"]
): kind is FormTriggerKind =>
  FORM_TRIGGER_KINDS.includes(kind as FormTriggerKind);

const Comparisons = ({
  ctx,
  path,
  values,
  label,
  entityId,
  required = false,
}: {
  ctx: Context;
  path: JsonPath;
  values:
    | { value_pointer: string; operator: string; operand: unknown }[]
    | undefined;
  label: string;
  entityId: string;
  required?: boolean;
}) => {
  const comparison = '{"value_pointer":"","operator":"eq","operand":true}';
  return (
    <section className="border-gray-5 max-tablet:pl-[9px] my-2 grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2.5 border-l pl-3">
      <h4 className="text-body font-semibold">{label}</h4>
      <StateGuide ctx={ctx} entityId={entityId} />
      {values?.map((_, index) => (
        <div className={fields} key={index}>
          <Field
            ctx={ctx}
            path={[...path, index, "value_pointer"]}
            label="Value pointer"
          />
          <Select
            ctx={ctx}
            path={[...path, index, "operator"]}
            label="Comparison"
            options={["eq", "ne", "lt", "lte", "gt", "gte"].map((value) => ({
              value,
              label: value,
            }))}
          />
          <Field
            ctx={ctx}
            path={[...path, index, "operand"]}
            label="Operand · exact JSON, canonical units"
            raw
          />
          <Button
            variant="outline"
            size="touch"
            className="max-w-full"
            disabled={required && values.length === 1}
            onClick={() =>
              values.length === 1
                ? ctx.apply(path, undefined)
                : ctx.sequence(path, (children) =>
                    children.filter((_unused, i) => i !== index)
                  )
            }
          >
            Remove comparison
          </Button>
        </div>
      ))}
      <Button
        variant="outline"
        size="touch"
        className="max-w-full"
        onClick={() =>
          values
            ? ctx.sequence(path, (children) => [...children, comparison])
            : ctx.apply(path, `[${comparison}]`)
        }
      >
        Add comparison
      </Button>
    </section>
  );
};
/** The Triggers of the edited Automation: add, edit and remove. */
export const TriggerEditor = ({ ctx }: { ctx: Context }) => {
  const [kind, setKind] = useState("cron");
  const { triggers } = ctx.document.definition;
  const add = () => {
    const id = newDocumentID(ctx.document, "trigger");
    const entity = firstEntity(ctx);
    let source: string | undefined;
    if (kind === "cron") {
      source = q({ id, kind, expression: "0 7 * * *" });
    }
    if (entity && kind === "entity_event") {
      source = q({ id, kind, entity_id: entity, event_name: "event" });
    }
    if (entity && kind === "observation") {
      source = q({ id, kind, entity_id: entity, dispositions: ["applied"] });
    }
    if (entity && kind === "held_state") {
      source = q({
        id,
        kind,
        entity_id: entity,
        comparisons: [{ value_pointer: "", operator: "eq", operand: true }],
        for_seconds: 1,
      });
    }
    if (source) {
      ctx.sequence(["triggers"], (children) => [...children, source]);
    }
  };
  return (
    <section className="min-w-0">
      <h4 className="text-body font-semibold">Triggers</h4>
      {triggers.length === 0 && (
        <p className={paragraph}>
          Manual only. Add a Trigger for automatic admission.
        </p>
      )}
      {triggers.map((trigger, index) => {
        const path: JsonPath = ["triggers", index];
        // Every kind this form owns; another build's kind stays read-only.
        const formEditable = isFormTriggerKind(trigger.kind);
        return (
          <details
            className="border-border border-t py-1"
            key={trigger.id}
            open
          >
            <summary className={summary}>
              {trigger.kind.replaceAll("_", " ")} · {trigger.id}
            </summary>
            <div className={fields}>
              {!formEditable && (
                <p className={paragraph}>
                  This Trigger kind is read-only here. Edit it in the JSON view.
                </p>
              )}
              {formEditable && trigger.kind !== "cron" && (
                <Select
                  ctx={ctx}
                  path={[...path, "entity_id"]}
                  label="Entity"
                  options={entityOptions(ctx)}
                />
              )}
              {trigger.kind === "cron" && (
                <Field
                  ctx={ctx}
                  path={[...path, "expression"]}
                  label="Cron · household timezone"
                />
              )}
              {trigger.kind === "entity_event" && (
                <Field
                  ctx={ctx}
                  path={[...path, "event_name"]}
                  label="Event name"
                />
              )}
              {trigger.kind === "held_state" && (
                <Field
                  ctx={ctx}
                  path={[...path, "for_seconds"]}
                  label="Held for · seconds"
                  raw
                />
              )}
              {trigger.kind === "observation" && (
                <Field
                  ctx={ctx}
                  path={[...path, "dispositions"]}
                  label="Dispositions · exact JSON array"
                  raw
                />
              )}
              {(trigger.kind === "held_state" ||
                trigger.kind === "observation") && (
                <>
                  <Comparisons
                    ctx={ctx}
                    path={[...path, "comparisons"]}
                    values={trigger.comparisons}
                    label="Current value comparisons"
                    entityId={trigger.entity_id}
                    required={trigger.kind === "held_state"}
                  />
                  {trigger.kind === "observation" && (
                    <Comparisons
                      ctx={ctx}
                      path={[...path, "previous_comparisons"]}
                      values={trigger.previous_comparisons}
                      label="Previous value comparisons"
                      entityId={trigger.entity_id}
                    />
                  )}
                </>
              )}
              <Button
                variant="outline"
                size="touch"
                className="max-w-full"
                onClick={() =>
                  ctx.sequence(["triggers"], (children) =>
                    children.filter((_, i) => i !== index)
                  )
                }
              >
                Remove Trigger
              </Button>
            </div>
          </details>
        );
      })}
      <div className={actions}>
        <label className="flex flex-wrap items-center gap-2">
          Trigger type{" "}
          <NativeSelect
            size="auto"
            className="w-auto max-w-full"
            value={kind}
            onChange={(event) => setKind(event.target.value)}
          >
            {FORM_TRIGGER_KINDS.map((value) => (
              <option key={value} value={value}>
                {value.replaceAll("_", " ")}
              </option>
            ))}
          </NativeSelect>
        </label>
        <Button
          variant="outline"
          size="touch"
          className="max-w-full"
          disabled={kind !== "cron" && !firstEntity(ctx)}
          onClick={add}
        >
          Add Trigger
        </Button>
      </div>
    </section>
  );
};
