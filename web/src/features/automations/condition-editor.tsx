import { useId } from "react";

import { editJsonSource } from "../../api/automation-json";
import type { JsonPath } from "../../api/automation-json";
import type { AutomationBranchCondition, Entity } from "../../api/types";
import { Button } from "../../components/button";
import { Select } from "../../components/select";
import { DateTimeEditor } from "./date-time-editor";
import { defaultTime } from "./date-time-editor-defaults";
import { triggerEntityIds } from "./definition-tree";
import { documentValue, newDocumentID } from "./document";
import type { AutomationDocument } from "./document";
import type { Commit } from "./flow/use-flow-history";
import { plainSchedule } from "./plain-wording";
import {
  Checks,
  DevicePick,
  DraftInput,
  ReadingFields,
  retargetComparison,
} from "./reading-fields";
import {
  defaultComparison,
  hasReadings,
  readingsFor,
  words,
} from "./reading-values";

const field = "grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1 text-label";
const condition = "grid min-w-0 grid-cols-1 gap-3";
const paragraph = "my-[5px] text-label text-muted-foreground";

export interface Resources {
  entities: Entity[];
}
export interface Context {
  document: AutomationDocument;
  resources: Resources;
  commit: Commit;
  apply: (path: JsonPath, raw: string | undefined) => void;
  sequence: (path: JsonPath, update: (children: string[]) => string[]) => void;
  invalid: Record<string, string>;
  setInvalid: (key: string, value: string | null) => void;
}

export const q = JSON.stringify;
export const Field = ({
  ctx,
  path,
  label,
  raw = false,
}: {
  ctx: Context;
  path: JsonPath;
  label: string;
  raw?: boolean;
}) => {
  let source = "";
  try {
    source = documentValue(ctx.document, path);
  } catch {
    /* optional value */
  }
  return (
    <DraftInput
      ctx={ctx}
      path={path}
      label={label}
      shown={raw || !source ? source : String(JSON.parse(source))}
      encode={raw ? (value) => value : q}
      error={
        raw
          ? "Enter a whole number from 1 to 2,592,000."
          : "Enter a valid value."
      }
    />
  );
};

const leafSource = (
  ctx: Context,
  kind: "date_time" | "entity_state" | "expression" | "trigger",
  id: string
): string | undefined => {
  if (kind === "date_time") {
    return q({ id, kind, time: defaultTime });
  }
  if (kind === "entity_state") {
    const entity = ctx.resources.entities.find(hasReadings);
    const [reading] = readingsFor(entity);
    return entity && reading
      ? q({ id, kind, entity_id: entity.id, ...defaultComparison(reading) })
      : undefined;
  }
  if (kind === "expression") {
    return q({ id, kind, expr: "true" });
  }
  const [trigger] = ctx.document.definition.triggers;
  return trigger ? q({ id, kind, trigger_ids: [trigger.id] }) : undefined;
};
export const Condition = ({
  ctx,
  value,
  path,
  reached,
}: {
  ctx: Context;
  value: AutomationBranchCondition;
  path: JsonPath;
  reached: boolean;
}) => {
  const kindID = useId();
  const none = value.kind === "not" && value.child.kind === "any";
  const grouped = none ? value.child : value;
  const childrenPath = none
    ? [...path, "child", "children"]
    : [...path, "children"];
  const available = ctx.resources.entities.some(hasReadings);
  const kinds = [
    { value: "entity_state", label: "State", disabled: !available },
    { value: "date_time", label: "Date and time" },
    { value: "all", label: "All" },
    { value: "any", label: "Any" },
    { value: "none", label: "None (not any)" },
    { value: "not", label: "Not" },
  ];
  if (reached) {
    kinds.push(
      { value: "expression", label: "Expression" },
      {
        value: "trigger",
        label: "Trigger",
        disabled: ctx.document.definition.triggers.length === 0,
      }
    );
  }
  const changeKind = (kind: string) => {
    if (
      (value.kind === "all" || value.kind === "any") &&
      (kind === "all" || kind === "any")
    ) {
      ctx.apply([...path, "kind"], q(kind));
      return;
    }
    if ((value.kind === "all" || value.kind === "any") && kind === "none") {
      const children = documentValue(ctx.document, [...path, "children"]);
      ctx.apply(
        path,
        `{"id":${q(value.id)},"kind":"not","child":{"id":${q(newDocumentID(ctx.document, "condition_group"))},"kind":"any","children":${children}}}`
      );
      return;
    }
    if (none && (kind === "all" || kind === "any")) {
      const children = documentValue(ctx.document, [
        ...path,
        "child",
        "children",
      ]);
      ctx.apply(
        path,
        `{"id":${q(value.id)},"kind":${q(kind)},"children":${children}}`
      );
      return;
    }
    if (["all", "any", "none", "not"].includes(kind)) {
      const child = editJsonSource(
        documentValue(ctx.document, path),
        ["id"],
        q(newDocumentID(ctx.document, "condition_child"))
      );
      let group: string;
      if (kind === "none") {
        group = `{"id":${q(value.id)},"kind":"not","child":{"id":${q(newDocumentID(ctx.document, "condition_group"))},"kind":"any","children":[${child}]}}`;
      } else if (kind === "not") {
        group = `{"id":${q(value.id)},"kind":"not","child":${child}}`;
      } else {
        group = `{"id":${q(value.id)},"kind":${q(kind)},"children":[${child}]}`;
      }
      ctx.apply(path, group);
      return;
    }
    if (
      kind === "date_time" ||
      kind === "entity_state" ||
      kind === "expression" ||
      kind === "trigger"
    ) {
      const source = leafSource(ctx, kind, value.id);
      if (source) {
        ctx.apply(path, source);
      }
    }
  };
  return (
    <div className={condition}>
      <div className={field}>
        <label htmlFor={kindID}>Condition type</label>
        <Select
          id={kindID}
          size="auto"
          value={none ? "none" : value.kind}
          options={kinds}
          onValueChange={(next) => {
            if (next !== null) {
              changeKind(next);
            }
          }}
        />
      </div>
      {value.kind === "date_time" && (
        <DateTimeEditor ctx={ctx} path={path} value={value} />
      )}
      {value.kind === "entity_state" && (
        <>
          <DevicePick
            ctx={ctx}
            entityId={value.entity_id}
            entities={ctx.resources.entities.filter(hasReadings)}
            change={(entity) => {
              const next = editJsonSource(
                documentValue(ctx.document, path),
                ["entity_id"],
                q(entity.id)
              );
              ctx.apply(
                path,
                retargetComparison(next, [], value, readingsFor(entity))
              );
            }}
          />
          <ReadingFields
            ctx={ctx}
            path={path}
            entityId={value.entity_id}
            comparison={value}
          />
          {value.max_age_seconds === undefined ? (
            <Button
              variant="outline"
              size="touch"
              className="max-w-full"
              onClick={() => ctx.apply([...path, "max_age_seconds"], "60")}
            >
              Add maximum State age
            </Button>
          ) : (
            <>
              <Field
                ctx={ctx}
                path={[...path, "max_age_seconds"]}
                label="Maximum State age · seconds"
                raw
              />
              <p className={paragraph}>
                Use 1–2,592,000 seconds. Older evidence is unknown, not false.
              </p>
              <Button
                variant="outline"
                size="touch"
                className="max-w-full"
                onClick={() =>
                  ctx.apply([...path, "max_age_seconds"], undefined)
                }
              >
                Remove maximum State age
              </Button>
            </>
          )}
        </>
      )}
      {value.kind === "expression" && (
        <Field ctx={ctx} path={[...path, "expr"]} label="Expression" />
      )}
      {value.kind === "trigger" && (
        <Checks
          ctx={ctx}
          path={[...path, "trigger_ids"]}
          label="Started by"
          values={value.trigger_ids}
          options={ctx.document.definition.triggers.map((trigger) => {
            const device =
              trigger.kind === "cron"
                ? (plainSchedule(trigger.expression) ?? trigger.expression)
                : triggerEntityIds(trigger)
                    .map(
                      (id) =>
                        ctx.resources.entities.find((item) => item.id === id)
                          ?.name ?? id
                    )
                    .join(", then ");
            const detail =
              trigger.kind === "entity_event"
                ? words(trigger.event_name)
                : words(trigger.kind);
            return {
              value: trigger.id,
              label: `${device} · ${detail} · ${trigger.id}`,
            };
          })}
        />
      )}
      {(grouped.kind === "all" || grouped.kind === "any") && (
        <>
          <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5">
            {grouped.children.map((child, index) => (
              <div
                className="border-border grid min-w-0 gap-2 border-l pl-3"
                key={child.id}
              >
                <Condition
                  ctx={ctx}
                  value={child}
                  path={[...childrenPath, index]}
                  reached={reached}
                />
                <Button
                  variant="outline"
                  size="touch"
                  className="max-w-full"
                  disabled={grouped.children.length === 1}
                  onClick={() =>
                    ctx.sequence(childrenPath, (children) =>
                      children.filter((_, i) => i !== index)
                    )
                  }
                >
                  Remove Condition
                </Button>
              </div>
            ))}
          </div>
          <Button
            variant="outline"
            size="touch"
            className="max-w-full"
            onClick={() => {
              const source = leafSource(
                ctx,
                available ? "entity_state" : "date_time",
                newDocumentID(ctx.document, "condition")
              );
              if (source) {
                ctx.sequence(childrenPath, (children) => [...children, source]);
              }
            }}
          >
            Add Condition
          </Button>
        </>
      )}
      {value.kind === "not" && !none && (
        <Condition
          ctx={ctx}
          value={value.child}
          path={[...path, "child"]}
          reached={reached}
        />
      )}
    </div>
  );
};
