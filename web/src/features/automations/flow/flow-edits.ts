import {
  editJsonSequence,
  editJsonSource,
  jsonSourceAt,
} from "../../../api/automation-json";
import type { JsonPath } from "../../../api/automation-json";
import {
  documentValue,
  editAutomationDocument,
  newDocumentID,
  readAutomationDocument,
  sequenceDocument,
} from "../document";
import type { AutomationDocument } from "../document";
import type { InsertPoint } from "./flow-model";

/** The Steps the `+` menu offers, each with a valid starting definition. */
export type NewStepKind =
  | "command"
  | "delay"
  | "notification"
  | "if"
  | "choose";

/**
 * What new Steps start with until the person picks something else. Either is
 * absent until Core's lists arrive, and the Steps that need it can't be added.
 */
export interface EditContext {
  /** An Entity a new Command or Condition names. */
  entityId?: string;
  /** A destination a new Notification uses. */
  destinationId?: string;
}

/** Whether a new Step of this kind has what it needs to start valid. */
export const canStart = (kind: NewStepKind, ctx: EditContext) => {
  if (kind === "notification") {
    return Boolean(ctx.destinationId);
  }
  return kind === "delay" || Boolean(ctx.entityId);
};

const needed = (value: string | undefined, what: string) => {
  if (!value) {
    throw new Error(`Hearth hasn't loaded any ${what} yet.`);
  }
  return value;
};

const placeholderWait = (document: AutomationDocument, taken: Set<string>) => {
  const id = freshId(document, "wait", taken);
  return { id, kind: "delay", duration_ms: 60_000 };
};

/** `newDocumentID` only sees ids already in the source; also skip ones this edit took. */
const freshId = (
  document: AutomationDocument,
  prefix: string,
  taken: Set<string>
) => {
  const first = newDocumentID(document, prefix);
  let id = first;
  for (let index = 1; taken.has(id); index += 1) {
    id = `${first}_${index}`;
  }
  taken.add(id);
  return id;
};

const condition = (
  document: AutomationDocument,
  ctx: EditContext,
  taken: Set<string>
) => ({
  id: freshId(document, "check", taken),
  kind: "entity_state",
  entity_id: needed(ctx.entityId, "devices"),
  value_pointer: "",
  operator: "eq",
  operand: true,
});

export const newStep = (
  document: AutomationDocument,
  kind: NewStepKind,
  ctx: EditContext
): Record<string, unknown> => {
  const taken = new Set<string>();
  switch (kind) {
    case "command": {
      return {
        id: freshId(document, "action", taken),
        kind: "command",
        entity_id: needed(ctx.entityId, "devices"),
        operation: "set",
        parameters: { value: true },
      };
    }
    case "delay": {
      return placeholderWait(document, taken);
    }
    case "notification": {
      return {
        id: freshId(document, "message", taken),
        kind: "notification",
        destination_id: needed(ctx.destinationId, "places to send messages"),
        title: "Hearth",
        message: "Something happened",
      };
    }
    case "if": {
      // A sequence needs at least one Step, so a new If starts with a Wait.
      return {
        id: freshId(document, "if", taken),
        kind: "if",
        conditions: condition(document, ctx, taken),
        // oxlint-disable-next-line unicorn/no-thenable -- the If Step's field is named `then`
        then: [placeholderWait(document, taken)],
      };
    }
    case "choose": {
      return {
        id: freshId(document, "choose", taken),
        kind: "choose",
        branches: [
          {
            id: freshId(document, "choice", taken),
            conditions: condition(document, ctx, taken),
            steps: [placeholderWait(document, taken)],
          },
        ],
      };
    }
    default: {
      throw new Error(`Unknown Step kind ${String(kind)}`);
    }
  }
};

export const insertStep = (
  document: AutomationDocument,
  at: InsertPoint,
  kind: NewStepKind,
  ctx: EditContext
): { document: AutomationDocument; id: string } => {
  const step = newStep(document, kind, ctx);
  const source = JSON.stringify(step);
  const next = at.create
    ? editAutomationDocument(document, at.path, `[${source}]`)
    : sequenceDocument(document, at.path, (children) => [
        ...children.slice(0, at.index),
        source,
        ...children.slice(at.index),
      ]);
  return { document: next, id: String(step.id) };
};

/**
 * Delete the Step at `path`. The only Step of an Else or Default removes that
 * side; the only Step anywhere else is refused by validation, which the caller
 * shows.
 */
export const deleteStep = (
  document: AutomationDocument,
  path: JsonPath
): AutomationDocument => {
  const parent = path.slice(0, -1);
  const key = parent.at(-1);
  const siblings = JSON.parse(documentValue(document, parent)) as unknown[];
  if (siblings.length === 1 && (key === "else" || key === "default")) {
    return editAutomationDocument(document, parent, undefined);
  }
  if (siblings.length === 1) {
    throw new Error(
      "A path needs at least one Step. Delete the check around it instead."
    );
  }
  return editAutomationDocument(document, path, undefined);
};

/** Move the Step at `path` one place earlier or later within its sequence. */
export const moveStep = (
  document: AutomationDocument,
  path: JsonPath,
  by: -1 | 1
): AutomationDocument => {
  const index = Number(path.at(-1));
  return sequenceDocument(document, path.slice(0, -1), (children) => {
    const target = index + by;
    if (target < 0 || target >= children.length) {
      return children;
    }
    const next = [...children];
    [next[index], next[target]] = [next[target], next[index]];
    return next;
  });
};

/** Add a Choose branch after the last one, or an Else to an If. */
export const addSide = (
  document: AutomationDocument,
  checkPath: JsonPath,
  kind: "else" | "branch" | "default",
  ctx: EditContext
): AutomationDocument => {
  const taken = new Set<string>();
  if (kind === "branch") {
    const branch = {
      id: freshId(document, "choice", taken),
      conditions: condition(document, ctx, taken),
      steps: [placeholderWait(document, taken)],
    };
    return sequenceDocument(
      document,
      [...checkPath, "branches"],
      (children) => [...children, JSON.stringify(branch)]
    );
  }
  return editAutomationDocument(
    document,
    [...checkPath, kind],
    JSON.stringify([placeholderWait(document, taken)])
  );
};

/** Remove an Else, a Default, or one Choose branch (path ends at its index). */
export const removeSide = (
  document: AutomationDocument,
  path: JsonPath
): AutomationDocument => editAutomationDocument(document, path, undefined);

/** Replace the JSON at `path` with `source`; validation errors propagate. */
export const replaceAt = (
  document: AutomationDocument,
  path: JsonPath,
  source: string
): AutomationDocument => editAutomationDocument(document, path, source);

/** Whether `path` lies inside the Step at `step` (or is it). */
export const within = (path: JsonPath, step: JsonPath) =>
  step.every((key, index) => path[index] === key);

/**
 * Whether dropping the Step at `from` on `to` would change anything: never
 * into itself, and not into the gaps just before or after it.
 */
export const movesSomewhere = (from: JsonPath, to: InsertPoint) => {
  if (within(to.path, from)) {
    return false;
  }
  const parent = from.slice(0, -1);
  const index = Number(from.at(-1));
  const sameSequence =
    parent.length === to.path.length && within(to.path, parent);
  return !(sameSequence && (to.index === index || to.index === index + 1));
};

/** Where `to` points once the Step at `from` has been taken out. */
const afterRemoval = (from: JsonPath, to: InsertPoint): InsertPoint => {
  const parent = from.slice(0, -1);
  const index = Number(from.at(-1));
  if (!within(to.path, parent)) {
    return to;
  }
  if (to.path.length === parent.length) {
    return to.index > index ? { ...to, index: to.index - 1 } : to;
  }
  const below = Number(to.path[parent.length]);
  if (below <= index) {
    return to;
  }
  const path = [...to.path];
  path[parent.length] = below - 1;
  return { ...to, path };
};

/**
 * Move the Step at `from`, with everything inside it, to `to`. The Step's own
 * text is carried over, so exact values inside it are kept. An Else or
 * Default left empty goes away; any other empty path is refused.
 */
export const moveStepTo = (
  document: AutomationDocument,
  from: JsonPath,
  to: InsertPoint
): AutomationDocument => {
  if (!movesSomewhere(from, to)) {
    return document;
  }
  const parent = from.slice(0, -1);
  const step = jsonSourceAt(document.source, from);
  let source = editJsonSource(document.source, from, undefined);
  const left = (JSON.parse(jsonSourceAt(source, parent)) as unknown[]).length;
  const key = parent.at(-1);
  const emptied = left === 0 && (key === "else" || key === "default");
  if (left === 0 && !emptied) {
    throw new Error(
      "That would leave a path with no Steps. Move another Step there first, or delete the check."
    );
  }
  if (emptied) {
    // Before inserting, while `parent` still points at the right check.
    source = editJsonSource(source, parent, undefined);
  }
  const target = afterRemoval(from, to);
  source = target.create
    ? editJsonSource(source, target.path, `[${step}]`)
    : editJsonSequence(source, target.path, (children) => [
        ...children.slice(0, target.index),
        step,
        ...children.slice(target.index),
      ]);
  return readAutomationDocument(source);
};
