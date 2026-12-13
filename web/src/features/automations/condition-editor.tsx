import { useId } from "react";

import { editJsonSource } from "../../api/automation-json";
import type { JsonPath } from "../../api/automation-json";
import type { AutomationBranchCondition, Entity } from "../../api/types";
import { Button } from "../../components/button";
import { Input } from "../../components/input";
import { Select as Choice } from "../../components/select";
import {
  isQuantityField,
  resolveQuantity,
  stateFields,
} from "../views/bindings/state-fields";
import {
  editAutomationDocument,
  documentValue,
  newDocumentID,
} from "./document";
import type { AutomationDocument } from "./document";
import type { Commit } from "./flow/use-flow-history";

const field = "grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1 text-label";
const condition =
  "my-2 grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2.5 border-l border-gray-5 pl-3 max-tablet:pl-[9px]";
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
const keyOf = (path: JsonPath) => JSON.stringify(path);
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
  const controlID = useId();
  const errorID = `${controlID}-error`;
  const key = keyOf(path);
  let source = "";
  try {
    source = documentValue(ctx.document, path);
  } catch {
    /* optional value */
  }
  const draft = ctx.invalid[key];
  const invalid = draft !== undefined;
  let shown: string;
  if (invalid) {
    shown = draft;
  } else if (raw) {
    shown = source;
  } else {
    shown = source ? String(JSON.parse(source)) : "";
  }
  const update = (value: string) => {
    ctx.commit((current) => {
      let next: AutomationDocument;
      try {
        next = editAutomationDocument(current, path, raw ? value : q(value));
      } catch {
        // Keep incomplete input local, without a history entry or canvas error.
        ctx.setInvalid(key, value);
        return;
      }
      ctx.setInvalid(key, null);
      return next;
    });
  };
  return (
    <div className={field}>
      <label htmlFor={controlID}>{label}</label>
      <Input
        id={controlID}
        size="auto"
        value={shown}
        aria-invalid={invalid}
        aria-describedby={invalid ? errorID : undefined}
        onChange={(event) => update(event.target.value)}
      />
      {invalid && (
        <small id={errorID} role="alert" className="text-destructive">
          This value is invalid for this field
          {raw ? "; check its JSON and allowed range" : ""}.
        </small>
      )}
    </div>
  );
};
export const Select = ({
  ctx,
  path,
  label,
  options,
}: {
  ctx: Context;
  path: JsonPath;
  label: string;
  options: { value: string; label: string }[];
}) => {
  let current = "";
  try {
    current = JSON.parse(documentValue(ctx.document, path));
  } catch {
    /* absent */
  }
  return (
    <label className={field}>
      <span>{label}</span>
      <Choice
        size="auto"
        aria-label={label}
        value={current}
        options={
          options.some((option) => option.value === current)
            ? options
            : [{ value: current, label: current || "Select…" }, ...options]
        }
        onValueChange={(next) => {
          if (next !== null) {
            ctx.apply(path, q(next));
          }
        }}
      />
    </label>
  );
};
export const entityOptions = (ctx: Context) =>
  ctx.resources.entities.map((entity) => ({
    value: entity.id,
    label: `${entity.name} · ${entity.id}`,
  }));
export const firstEntity = (ctx: Context) => ctx.resources.entities[0]?.id;
export const StateGuide = ({
  ctx,
  entityId,
}: {
  ctx: Context;
  entityId: string;
}) => {
  const entity = ctx.resources.entities.find((item) => item.id === entityId);
  const fields =
    entity && Object.hasOwn(stateFields, entity.type)
      ? stateFields[entity.type]
      : undefined;
  if (!entity || !fields) {
    return (
      <p className={paragraph}>
        Use a JSON Pointer into the State value; canonical field guidance is
        unavailable for this Entity.
      </p>
    );
  }
  return (
    <div className="text-label text-muted-foreground">
      <span>State fields · canonical units</span>
      <ul className="pl-[18px]">
        {Object.entries(fields).map(([path, stateField]) => {
          let unit: string = stateField.value_type;
          if (isQuantityField(stateField)) {
            try {
              ({ unit } = resolveQuantity(stateField, entity.support));
            } catch {
              unit = "unit unavailable from Entity support";
            }
          }
          return (
            <li key={path}>
              <code>{path || '"" (root)'}</code> · {unit}
              {stateField.presence === "sometimes" ? " · may be absent" : ""}
            </li>
          );
        })}
      </ul>
    </div>
  );
};
const leafSource = (
  ctx: Context,
  kind: "entity_state" | "expression" | "trigger",
  id: string
): string | undefined => {
  if (kind === "entity_state") {
    const entity = firstEntity(ctx);
    return entity
      ? q({
          id,
          kind,
          entity_id: entity,
          value_pointer: "",
          operator: "eq",
          operand: true,
        })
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
  const kinds = [
    { value: "entity_state", label: "State" },
    { value: "all", label: "All" },
    { value: "any", label: "Any" },
    { value: "none", label: "None (not any)" },
    { value: "not", label: "Not" },
  ];
  if (reached) {
    kinds.push(
      { value: "expression", label: "Expression" },
      { value: "trigger", label: "Trigger" }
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
      <label className={field} htmlFor={kindID}>
        <span>Condition type</span>
        <Choice
          id={kindID}
          size="auto"
          aria-label="Condition type"
          value={none ? "none" : value.kind}
          options={kinds}
          onValueChange={(next) => {
            if (next !== null) {
              changeKind(next);
            }
          }}
        />
      </label>
      {value.kind === "entity_state" && (
        <>
          <Select
            ctx={ctx}
            path={[...path, "entity_id"]}
            label="Entity"
            options={entityOptions(ctx)}
          />
          <Field
            ctx={ctx}
            path={[...path, "value_pointer"]}
            label="State value pointer"
          />
          <StateGuide ctx={ctx} entityId={value.entity_id} />
          <Select
            ctx={ctx}
            path={[...path, "operator"]}
            label="Comparison"
            options={["eq", "ne", "lt", "lte", "gt", "gte"].map((operator) => ({
              value: operator,
              label: operator,
            }))}
          />
          <Field
            ctx={ctx}
            path={[...path, "operand"]}
            label="Operand · exact JSON, canonical units"
            raw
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
        <Field
          ctx={ctx}
          path={[...path, "trigger_ids"]}
          label="Trigger IDs · exact JSON array"
          raw
        />
      )}
      {(value.kind === "all" || value.kind === "any") && (
        <>
          <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5">
            {value.children.map((child, index) => (
              <div key={child.id}>
                <Condition
                  ctx={ctx}
                  value={child}
                  path={[...path, "children", index]}
                  reached={reached}
                />
                <Button
                  variant="outline"
                  size="touch"
                  className="max-w-full"
                  disabled={value.children.length === 1}
                  onClick={() =>
                    ctx.sequence([...path, "children"], (children) =>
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
                reached ? "expression" : "entity_state",
                newDocumentID(ctx.document, "condition")
              );
              if (source) {
                ctx.sequence([...path, "children"], (children) => [
                  ...children,
                  source,
                ]);
              }
            }}
          >
            Add Condition
          </Button>
        </>
      )}
      {value.kind === "not" && (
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
