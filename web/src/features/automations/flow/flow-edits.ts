import {
  editJsonSequence,
  editJsonSource,
  jsonSourceAt,
} from "../../../api/automation-json";
import type { JsonPath } from "../../../api/automation-json";
import type { AutomationComparison, Entity } from "../../../api/types";
import { defaultTime } from "../date-time-editor-defaults";
import {
  documentValue,
  editAutomationDocument,
  newDocumentID,
  readAutomationDocument,
  sequenceDocument,
} from "../document";
import type { AutomationDocument } from "../document";
import {
  compatible,
  defaultComparison,
  hasReadings,
  readingsFor,
} from "../reading-values";
import type { CommandStart } from "./flow-facts";
import type { InsertPoint } from "./flow-model";

/** The Steps the `+` menu offers, each with a valid starting definition. */
export type NewStepKind =
  | "read_state"
  | "set_variables"
  | "command"
  | "delay"
  | "notification"
  | "if"
  | "choose";

type ConditionStart =
  | { entityId: string; comparison: AutomationComparison }
  | { entityId?: never; comparison?: never };

/** Prefer power, then the first supported reading with a usable value. */
export const conditionStart = (entities: readonly Entity[]): ConditionStart => {
  const power = entities.find((entity) => entity.type.endsWith(".power/v1"));
  for (const entity of power ? [power, ...entities] : entities) {
    if (!hasReadings(entity)) {
      continue;
    }
    for (const reading of readingsFor(entity)) {
      const comparison = defaultComparison(reading);
      if (compatible(reading, comparison)) {
        return { entityId: entity.id, comparison };
      }
    }
  }
  return {};
};

/** Steps are available once the household can supply valid starting values. */
export type EditContext = ConditionStart & {
  readEntityId?: string;
  /** The Command a new Action starts with; absent when none can start valid. */
  command?: CommandStart;
  /** A destination a new Notification uses. */
  destinationId?: string;
};

/** Whether a new Step of this kind has what it needs to start valid. */
export const canStart = (kind: NewStepKind, ctx: EditContext) => {
  if (kind === "notification") {
    return Boolean(ctx.destinationId);
  }
  if (kind === "command") {
    return Boolean(ctx.command);
  }
  return kind !== "read_state" || Boolean(ctx.entityId);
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
) => {
  const id = freshId(document, "check", taken);
  return ctx.entityId
    ? { id, kind: "entity_state", entity_id: ctx.entityId, ...ctx.comparison }
    : { id, kind: "date_time", time: defaultTime };
};

const newStep = (
  document: AutomationDocument,
  kind: NewStepKind,
  ctx: EditContext
): Record<string, unknown> => {
  const taken = new Set<string>();
  switch (kind) {
    case "read_state": {
      return {
        id: freshId(document, "read", taken),
        kind,
        entity_id: needed(ctx.readEntityId, "devices with readings"),
        value_pointer: "",
      };
    }
    case "set_variables": {
      return {
        id: freshId(document, "set", taken),
        kind,
        assignments: { [newDocumentID(document, "value")]: null },
      };
    }
    case "command": {
      return {
        id: freshId(document, "action", taken),
        kind: "command",
        entity_id: needed(ctx.command?.entityId, "devices that take Actions"),
        operation: ctx.command?.operation,
        parameters: ctx.command?.parameters,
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
 * Take the Step at `path` out of `source`. The only Step of an Else or Default
 * takes that side with it; the only Step anywhere else is refused.
 */
const takeStep = (source: string, path: JsonPath): string => {
  const parent = path.slice(0, -1);
  const key = parent.at(-1);
  const count = (JSON.parse(jsonSourceAt(source, parent)) as unknown[]).length;
  if (count === 1 && (key === "else" || key === "default")) {
    return editJsonSource(source, parent, undefined);
  }
  if (count === 1) {
    throw new Error(
      "A path needs at least one Step. Add or move another Step there first, or delete the check around it."
    );
  }
  return editJsonSource(source, path, undefined);
};

/** Delete the Step at `path`, as `takeStep` allows. */
export const deleteStep = (
  document: AutomationDocument,
  path: JsonPath
): AutomationDocument =>
  readAutomationDocument(takeStep(document.source, path));

/** Move the Step at `path` one place earlier or later within its sequence. */
export const moveStep = (
  document: AutomationDocument,
  path: JsonPath,
  by: -1 | 1
): AutomationDocument => {
  const index = Number(path.at(-1));
  const target = index + by;
  if (target < 0 || target >= siblingCount(document, path)) {
    return document;
  }
  return sequenceDocument(document, path.slice(0, -1), (children) => {
    const next = [...children];
    [next[index], next[target]] = [next[target], next[index]];
    return next;
  });
};

/** How many entries share the sequence that holds `path`. */
export const siblingCount = (document: AutomationDocument, path: JsonPath) =>
  (JSON.parse(documentValue(document, path.slice(0, -1))) as unknown[]).length;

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

/**
 * Replace the JSON at `path` with `source`, or remove it when `source` is
 * undefined; validation errors propagate.
 */
export const replaceAt = (
  document: AutomationDocument,
  path: JsonPath,
  source: string | undefined
): AutomationDocument => editAutomationDocument(document, path, source);

/** Set the field at `path` to `value`. */
export const setField = (
  document: AutomationDocument,
  path: JsonPath,
  value: unknown
): AutomationDocument => replaceAt(document, path, JSON.stringify(value));

/** Give the Automation an Only if using the same reading as a new check. */
export const addOnlyIf = (
  document: AutomationDocument,
  ctx: EditContext
): AutomationDocument =>
  setField(document, ["conditions"], condition(document, ctx, new Set()));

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
 * text is carried over, so exact values inside it are kept. Taking it out
 * follows `takeStep`.
 */
export const moveStepTo = (
  document: AutomationDocument,
  from: JsonPath,
  to: InsertPoint
): AutomationDocument => {
  if (!movesSomewhere(from, to)) {
    return document;
  }
  const step = jsonSourceAt(document.source, from);
  // An emptied side goes before inserting, while `from` still points at it.
  let source = takeStep(document.source, from);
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
