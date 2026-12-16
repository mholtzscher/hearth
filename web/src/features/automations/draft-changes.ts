import { jsonSourceAt } from "../../api/automation-json";
import type { AutomationStep } from "../../api/types";
import type { AutomationDocument } from "./document";
import { startNodeId } from "./flow/flow-model";
import { graphAdmissionId } from "./graph/graph-model";
import { kindLabel } from "./step-label";

interface Entry {
  name: string;
  value: string;
  node?: string;
  parent?: string;
}

const indexDraft = ({ source, definition }: AutomationDocument) => {
  const entries = new Map<string, Entry>();
  const triggers = jsonSourceAt(source, ["triggers"]);
  for (const [index, trigger] of definition.triggers.entries()) {
    entries.set(`trigger:${trigger.id}`, {
      name: "Trigger",
      value: jsonSourceAt(triggers, [index]),
      node: startNodeId(trigger.id, definition.triggers.length),
      parent: "triggers",
    });
  }
  const visit = (
    steps: AutomationStep[],
    sequence: string,
    parent: string,
    arm?: string
  ) => {
    for (const [index, step] of steps.entries()) {
      const raw = jsonSourceAt(sequence, [index]);
      const key = `step:${step.id}`;
      const label = kindLabel[step.kind];
      const entry = {
        name: arm ? `${label} (${arm})` : label,
        node: step.id,
        parent,
        value: raw,
      };
      entries.set(key, entry);
      if (step.kind === "if") {
        entry.value = jsonSourceAt(raw, ["conditions"]);
        visit(step.then, jsonSourceAt(raw, ["then"]), `${key}/then`, "Yes");
        if (step.else) {
          visit(step.else, jsonSourceAt(raw, ["else"]), `${key}/else`, "No");
        }
      }
      if (step.kind === "choose") {
        entry.value = "choose";
        for (const [i, branch] of step.branches.entries()) {
          const branchKey = `branch:${step.id}/${branch.id}`;
          const path = `Path ${i + 1}`;
          entries.set(branchKey, {
            name: path,
            parent: `${key}/branches`,
            value: jsonSourceAt(raw, ["branches", i, "conditions"]),
          });
          visit(
            branch.steps,
            jsonSourceAt(raw, ["branches", i, "steps"]),
            branchKey,
            path
          );
        }
        if (step.default) {
          visit(
            step.default,
            jsonSourceAt(raw, ["default"]),
            `${key}/default`,
            "Otherwise"
          );
        }
      }
    }
  };
  visit(definition.steps, jsonSourceAt(source, ["steps"]), "steps");
  return entries;
};

// Ignore index shifts caused by insertion or removal. Only compare the
// relative order of siblings that are still in the same sequence.
const positions = (entries: Map<string, Entry>, other: Map<string, Entry>) => {
  const counts = new Map<string, number>();
  const result = new Map<string, number>();
  for (const [key, { parent }] of entries) {
    if (parent && other.get(key)?.parent === parent) {
      const index = counts.get(parent) ?? 0;
      counts.set(parent, index + 1);
      result.set(key, index);
    }
  }
  return result;
};

export interface DraftChange {
  key: string;
  label: string;
}

export const draftChanges = (
  saved: AutomationDocument | null,
  current: AutomationDocument
) => {
  const before = saved ? indexDraft(saved) : new Map<string, Entry>();
  const after = indexDraft(current);
  const oldPositions = positions(before, after);
  const newPositions = positions(after, before);
  const marks = new Map<string, "Added" | "Changed">();
  const branches = new Map<string, string>();
  const rows: DraftChange[] = [];
  const { triggers, conditions } = current.definition;
  const start = startNodeId(triggers[0]?.id ?? "", triggers.length);
  if (saved) {
    for (const [key, name] of [
      ["name", "Name"],
      ["enabled", "Automatic Runs"],
      ["conditions", "Only if"],
      ["variables", "Variables"],
      ["variables_expr", "Variable expressions"],
    ] as const) {
      const value = (doc: AutomationDocument) =>
        doc.definition[key] === undefined
          ? undefined
          : jsonSourceAt(doc.source, [key]);
      if (value(saved) !== value(current)) {
        rows.push({ key, label: `Changed: ${name}` });
        marks.set(start, "Changed");
        if (key === "conditions" && conditions) {
          marks.set(
            graphAdmissionId,
            saved.definition.conditions ? "Changed" : "Added"
          );
        }
      }
    }
  } else {
    marks.set(start, "Added");
    if (conditions) {
      marks.set(graphAdmissionId, "Added");
    }
  }
  for (const [key, entry] of after) {
    const old = before.get(key);
    if (
      old &&
      old.value === entry.value &&
      old.parent === entry.parent &&
      oldPositions.get(key) === newPositions.get(key)
    ) {
      continue;
    }
    const mark = old ? "Changed" : "Added";
    rows.push({ key, label: `${mark}: ${entry.name}` });
    if (entry.node) {
      marks.set(entry.node, mark);
    } else {
      branches.set(key, mark);
    }
  }
  for (const [key, entry] of before) {
    if (!after.has(key)) {
      rows.push({ key, label: `Removed: ${entry.name}` });
    }
  }
  return { marks, branches, rows };
};
