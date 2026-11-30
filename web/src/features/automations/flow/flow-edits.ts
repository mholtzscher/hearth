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

type Json = Record<string | number, unknown>;

const at = (root: unknown, path: JsonPath): Json => {
  let value = root as Json;
  for (const key of path) {
    value = value[key] as Json;
  }
  return value;
};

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

/**
 * Move the Step at `from`, with everything inside it, to `to`. Paths are
 * resolved against the definition before the move, so the Step is swapped for
 * a marker first, inserted, and only then is the marker removed. An Else or
 * Default left empty goes away; any other empty path is refused by validation.
 */
export const moveStepTo = (
  document: AutomationDocument,
  from: JsonPath,
  to: InsertPoint
): AutomationDocument => {
  if (!movesSomewhere(from, to)) {
    return document;
  }
  const value: unknown = JSON.parse(document.source);
  const source = at(value, from.slice(0, -1)) as unknown as unknown[];
  const index = Number(from.at(-1));
  const step = source[index];
  const marker = {};
  source[index] = marker;
  if (to.create) {
    at(value, to.path.slice(0, -1))[String(to.path.at(-1))] = [];
  }
  (at(value, to.path) as unknown as unknown[]).splice(to.index, 0, step);
  source.splice(source.indexOf(marker), 1);
  const key = from.at(-2);
  const owner = at(value, from.slice(0, -2));
  if (source.length === 0 && key === "else") {
    delete owner.else;
  } else if (source.length === 0 && key === "default") {
    delete owner.default;
  } else if (source.length === 0) {
    throw new Error(
      "That would leave a path with no Steps. Move another Step there first, or delete the check."
    );
  }
  return readAutomationDocument(JSON.stringify(value, null, 2));
};
