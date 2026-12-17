import { automationChangeSchema } from "../../api/agent";
import type { AutomationChanges } from "../../api/agent";
import {
  automationJsonFieldSource,
  editJsonSequence,
  editJsonSource,
  jsonSourceAt,
} from "../../api/automation-json";
import type { JsonPath } from "../../api/automation-json";
import { readAutomationDocument } from "./document";
import type { AutomationDocument } from "./document";

export type Change = AutomationChanges["changes"][number];
type Position = Extract<Change, { op: "move" }>["at"];
type ObjectNode = Record<string, unknown>;
const object = (value: unknown): value is ObjectNode =>
  !!value && typeof value === "object" && !Array.isArray(value);

const reasons = {
  invalid_change: "This change has an unsupported format.",
  invalid_target: "The item name is invalid.",
  invalid_pointer: "The field or its parent no longer exists here.",
  invalid_position: "This item can’t go there.",
  id_mismatch: "A replacement must keep the same ID.",
  target_not_found: "The item or its destination is no longer in the draft.",
  invalid_definition: "This would leave the Automation incomplete.",
};
type Code = keyof typeof reasons;
class ChangeError extends Error {
  readonly code: Code;
  constructor(code: Code) {
    super(reasons[code]);
    this.code = code;
    this.name = "ChangeError";
  }
}

interface Location {
  path: JsonPath;
  node: ObjectNode;
}
const locations = function* locations(
  parent: ObjectNode,
  path: JsonPath,
  key: string,
  prefix: string
): Generator<[string, Location]> {
  const items = parent[key];
  if (!Array.isArray(items)) {
    return;
  }
  for (const [i, node] of items.entries()) {
    if (!object(node)) {
      continue;
    }
    const child = [...path, key, i];
    yield [prefix + node.id, { path: child, node }];
    if (key === "branches") {
      yield* locations(node, child, "steps", "step:");
    } else if (key !== "triggers") {
      yield* locations(node, child, "branches", `branch:${node.id}/`);
      for (const arm of ["then", "else", "default"]) {
        yield* locations(node, child, arm, "step:");
      }
    }
  }
};
const find = (root: ObjectNode, target: string): Location => {
  if (target === "automation") {
    return { node: root, path: [] };
  }
  const items = target.startsWith("trigger:")
    ? locations(root, [], "triggers", "trigger:")
    : locations(root, [], "steps", "step:");
  for (const [id, location] of items) {
    if (id === target) {
      return location;
    }
  }
  throw new ChangeError("target_not_found");
};

const destination = (root: ObjectNode, at: Position) => {
  if (!("into" in at)) {
    const { path } = find(root, "before" in at ? at.before : at.after);
    return {
      path: path.slice(0, -1),
      index: Number(path.at(-1)) + Number("after" in at),
      exists: true,
    };
  }
  const [owner, arm] = at.into.split("/");
  const branch = at.into.startsWith("branch:");
  const key = branch ? "steps" : (arm ?? owner);
  const container = arm ? owner : "automation";
  const { node, path } = find(root, branch ? at.into : container);
  const items = node[key];
  if (
    (!Array.isArray(items) && key !== "else" && key !== "default") ||
    (arm &&
      !branch &&
      node.kind !== (key === "then" || key === "else" ? "if" : "choose"))
  ) {
    throw new ChangeError("invalid_position");
  }
  return {
    path: [...path, key],
    index: at.position === "end" && Array.isArray(items) ? items.length : 0,
    exists: Array.isArray(items),
  };
};

// A Step is reached only through structural sequences, never through JSON
// payloads that happen to contain the same field names.
const isStepPath = (path: JsonPath) => {
  let needsSteps = true;
  for (let i = 0; i < path.length; i += 2) {
    const key = path[i];
    if (typeof path[i + 1] !== "number") {
      return false;
    }
    if (
      needsSteps
        ? key !== "steps"
        : !["then", "else", "default", "branches"].includes(String(key))
    ) {
      return false;
    }
    needsSteps = key === "branches";
  }
  return !needsSteps;
};

const remove = (source: string, path: JsonPath) => {
  const key = path.at(-2);
  if (
    typeof path.at(-1) === "number" &&
    (key === "else" || key === "default") &&
    isStepPath(path.slice(0, -2))
  ) {
    const parent = JSON.parse(jsonSourceAt(source, path.slice(0, -2)));
    if (
      parent.kind === (key === "else" ? "if" : "choose") &&
      parent[key].length === 1
    ) {
      return editJsonSource(source, path.slice(0, -1), undefined);
    }
  }
  return editJsonSource(source, path, undefined);
};

const editField = (
  source: string,
  loc: Location,
  pointer: string,
  replacement: string | undefined
) => {
  let current: unknown = loc.node;
  const path = [...loc.path];
  const tokens = pointer.slice(1).split("/");
  for (const [i, token] of tokens.entries()) {
    const key = token.replaceAll("~1", "/").replaceAll("~0", "~");
    const setting = i === tokens.length - 1 && replacement !== undefined;
    if (Array.isArray(current)) {
      if (key === "-" && setting) {
        return editJsonSequence(source, path, (items) => [
          ...items,
          replacement,
        ]);
      }
      const index = Number(key);
      if (
        !Number.isInteger(index) ||
        index < 0 ||
        String(index) !== key ||
        index >= current.length
      ) {
        throw new ChangeError("invalid_pointer");
      }
      path.push(index);
      current = current[index];
    } else if (object(current) && (Object.hasOwn(current, key) || setting)) {
      path.push(key);
      current = current[key];
    } else {
      throw new ChangeError("invalid_pointer");
    }
  }
  return replacement === undefined
    ? remove(source, path)
    : editJsonSource(source, path, replacement);
};

const sequenceKind = (path: JsonPath) => {
  const key = path.at(-1);
  return key === "branches" || key === "triggers" ? key : "steps";
};
const place = (
  source: string,
  root: ObjectNode,
  change: Extract<Change, { op: "insert" | "move" }>,
  rawValue: string | undefined
) => {
  let to: ReturnType<typeof destination>;
  let detached = source;
  let value: string;
  if (change.op === "move") {
    const moving = find(root, change.target);
    to = destination(root, change.at);
    if (
      !moving.path.length ||
      sequenceKind(moving.path.slice(0, -1)) !== sequenceKind(to.path)
    ) {
      throw new ChangeError("invalid_position");
    }
    value = jsonSourceAt(source, moving.path);
    detached = remove(source, moving.path);
    try {
      to = destination(JSON.parse(detached), change.at);
    } catch {
      throw new ChangeError("invalid_position");
    }
  } else {
    to = destination(root, change.at);
    value = rawValue ?? JSON.stringify(change.value);
  }
  return to.exists
    ? editJsonSequence(detached, to.path, (items) =>
        items.toSpliced(to.index, 0, value)
      )
    : editJsonSource(detached, to.path, `[${value}]`);
};

const parseChange = (input: unknown) => {
  const parsed = automationChangeSchema.safeParse(input);
  if (!parsed.success) {
    const [field] = parsed.error.issues[0].path;
    if (field === "at") {
      throw new ChangeError("invalid_position");
    }
    if (
      field === "target" &&
      object(input) &&
      input.op === "move" &&
      input.target === "automation"
    ) {
      throw new ChangeError("invalid_position");
    }
    if (field === "target") {
      throw new ChangeError("invalid_target");
    }
    if (
      field === "pointer" &&
      object(input) &&
      typeof input.pointer === "string"
    ) {
      throw new ChangeError("invalid_pointer");
    }
    throw new ChangeError("invalid_change");
  }
  return parsed.data;
};
const applyOne = (source: string, input: unknown) => {
  const change = parseChange(input);
  const rawValue = object(input)
    ? automationJsonFieldSource(input, "value")
    : undefined;
  const root = JSON.parse(source);
  if (change.op === "move" || change.op === "insert") {
    return place(source, root, change, rawValue);
  }
  const loc = find(root, change.target);
  if (change.pointer) {
    return editField(
      source,
      loc,
      change.pointer,
      change.op === "set"
        ? (rawValue ?? JSON.stringify(change.value))
        : undefined
    );
  }
  if (change.op === "remove") {
    if (change.pointer === "") {
      throw new ChangeError("invalid_pointer");
    }
    if (!loc.path.length) {
      throw new ChangeError("invalid_position");
    }
    return remove(source, loc.path);
  }
  if (
    !object(change.value) ||
    (loc.path.length && change.value.id !== loc.node.id)
  ) {
    throw new ChangeError("id_mismatch");
  }
  return editJsonSource(
    source,
    loc.path,
    rawValue ?? JSON.stringify(change.value)
  );
};

export type Outcome =
  | { applied: true }
  | { applied: false; code: Code; reason: string };
const failure = (error: unknown): Outcome => {
  const code = error instanceof ChangeError ? error.code : "invalid_definition";
  return { applied: false, code, reason: reasons[code] };
};

export const applyChanges = (
  base: AutomationDocument,
  changes: readonly unknown[]
) => {
  let { source } = base;
  const outcomes: Outcome[] = changes.map((change) => {
    try {
      source = applyOne(source, change);
      return { applied: true };
    } catch (error) {
      return failure(error);
    }
  });
  try {
    return { document: readAutomationDocument(source), outcomes };
  } catch {
    // A valid batch may temporarily empty a required sequence. Only fall
    // back to individually valid edits when the combined result is invalid.
    let document = base;
    for (const [i, change] of changes.entries()) {
      try {
        document = readAutomationDocument(applyOne(document.source, change));
        outcomes[i] = { applied: true };
      } catch (error) {
        if (outcomes[i].applied) {
          outcomes[i] = failure(error);
        }
      }
    }
    return { document, outcomes };
  }
};
