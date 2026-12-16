import { jsonSourceAt } from "../../api/automation-json";
import type { AutomationCommandStep, AutomationStep } from "../../api/types";
import type { AutomationDocument } from "./document";
import type { FlowFacts } from "./flow/flow-facts";
import { startNodeId } from "./flow/flow-model";
import { flowSummaries } from "./flow/flow-summaries";
import type { FlowSummary, FlowWords } from "./flow/flow-summaries";
import { graphAdmissionId } from "./graph/graph-model";
import { commandDescription } from "./plain-wording";
import { kindLabel } from "./step-label";

interface Entry {
  name: string;
  step?: AutomationStep;
  summary: (words: FlowWords) => string;
  value: string;
  node?: string;
  parent?: string;
}

const line = ({ subject, detail }: FlowSummary) =>
  detail ? `${subject} ${detail}` : subject;

const stepSummary = (words: FlowWords, step: AutomationStep) => {
  const card = words.stepCard(step);
  switch (step.kind) {
    case "notification": {
      return step.message === undefined
        ? "Message from expression"
        : `"${step.message}"`;
    }
    case "function": {
      return step.arguments_expr === undefined
        ? (card.detail ?? "")
        : "Arguments from expression";
    }
    case "set_variables": {
      return Object.keys({
        ...step.assignments,
        ...step.assignments_expr,
      }).join(", ");
    }
    case "sub_automation": {
      return card.subject;
    }
    case "command": {
      return card.code ? "Unknown device" : line(card);
    }
    default: {
      return line(card);
    }
  }
};

const indexDraft = ({ source, definition }: AutomationDocument) => {
  const entries = new Map<string, Entry>();
  const triggers = jsonSourceAt(source, ["triggers"]);
  for (const [index, trigger] of definition.triggers.entries()) {
    entries.set(`trigger:${trigger.id}`, {
      name: "Trigger",
      summary: (words) => line(words.triggerCard(trigger)),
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
      const entry: Entry = {
        step,
        summary: (words) =>
          step.kind === "if"
            ? line(
                words.conditionCard(step.conditions, [], definition.triggers)
              )
            : stepSummary(words, step),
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
        entry.value = '{"kind":"choose"}';
        for (const [i, branch] of step.branches.entries()) {
          const branchKey = `branch:${step.id}/${branch.id}`;
          const path = `Path ${i + 1}`;
          entries.set(branchKey, {
            name: path,
            summary: (words) =>
              line(
                words.conditionCard(branch.conditions, [], definition.triggers)
              ),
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
  kind: "Added" | "Changed" | "Removed";
  label: string;
  next?: string;
}

// Anchor removals to the next surviving node in the saved flow.
const flowOrder = (before: Map<string, Entry>, after: Map<string, Entry>) => {
  const removed = new Map<string, string[]>();
  let pending: string[] = [];
  for (const key of before.keys()) {
    if (!after.has(key)) {
      pending.push(key);
    } else if (pending.length) {
      removed.set(key, pending);
      pending = [];
    }
  }
  const keys = [...after.keys()].flatMap((key) => [
    ...(removed.get(key) ?? []),
    key,
  ]);
  return [...keys, ...pending];
};

const fieldNames: Record<string, string> = {
  max_age_seconds: "maximum age",
  on_unusable: "missing reading behavior",
  for_seconds: "duration",
  entity_id: "device",
  trigger_ids: "triggers",
  children: "conditions",
  child: "condition",
  operand: "value",
  contract_fingerprint: "contract",
  function_key: "function",
  value_pointer: "reading",
  expr: "expression",
  kind: "type",
};

const hiddenChange = (old: Entry, entry: Entry) => {
  if (old.value === entry.value) {
    return old.parent === entry.parent ? "order changed" : "path changed";
  }
  const previous: object = JSON.parse(old.value);
  const current: object = JSON.parse(entry.value);
  for (const key of new Set([
    ...Object.keys(previous),
    ...Object.keys(current),
  ])) {
    if (
      Object.hasOwn(previous, key) !== Object.hasOwn(current, key) ||
      (Object.hasOwn(current, key) &&
        jsonSourceAt(old.value, [key]) !== jsonSourceAt(entry.value, [key]))
    ) {
      const label =
        fieldNames[key] ??
        key.replace(/_(?:id|expr)$/u, "").replaceAll("_", " ");
      return `${label} changed`;
    }
  }
  return "details changed";
};

const commandChange = (
  words: FlowWords,
  name: string,
  old: AutomationCommandStep,
  step: AutomationCommandStep
) => {
  const before = words.stepCard(old);
  const after = words.stepCard(step);
  if (
    before.code ||
    after.code ||
    !before.detail ||
    !after.detail ||
    before.detail === after.detail
  ) {
    return;
  }
  const target = words.facts.entities.find(
    (item) => item.id === step.entity_id
  );
  if (target?.type === "hearth.brightness/v1") {
    const from = commandDescription(target, old)?.value;
    const to = commandDescription(target, step)?.value;
    if (from && to) {
      return {
        label: `${name.replace(kindLabel.command, "Brightness")} (${after.subject}) · ${from.replace("\u00A0%", "%")}`,
        next: to.replace("\u00A0%", "%"),
      };
    }
  }
  return {
    label: `${name} (${after.subject}) · ${before.detail}`,
    next: after.detail,
  };
};

const changeRow = (
  key: string,
  old: Entry | undefined,
  entry: Entry | undefined,
  words: FlowWords
): DraftChange => {
  if (!entry && old) {
    return {
      key,
      kind: "Removed",
      label: `${old.name} · ${old.summary(words)}`,
    };
  }
  if (!entry) {
    throw new Error("Missing draft change");
  }
  if (!old) {
    return {
      key,
      kind: "Added",
      label: `${entry.name} · ${entry.summary(words)}`,
    };
  }
  if (
    old.step?.kind === "command" &&
    entry.step?.kind === "command" &&
    old.step.entity_id === entry.step.entity_id &&
    old.name === entry.name
  ) {
    const change = commandChange(words, entry.name, old.step, entry.step);
    if (change) {
      return { key, kind: "Changed", ...change };
    }
  }
  const current = entry.summary(words);
  const previous = old.summary(words);
  const name = entry.name === "Trigger" ? "When" : entry.name;
  return {
    key,
    kind: "Changed",
    ...(previous === current
      ? { label: `${name} · ${hiddenChange(old, entry)}` }
      : { label: `${name} · ${previous}`, next: current }),
  };
};

export const draftChanges = (
  saved: AutomationDocument | null,
  current: AutomationDocument,
  facts?: FlowFacts
) => {
  const words = flowSummaries(
    facts ?? {
      entities: [],
      devices: [],
      automations: [],
      destinations: [],
      automationsLoaded: false,
    },
    "names"
  );
  const before = saved ? indexDraft(saved) : new Map<string, Entry>();
  const after = indexDraft(current);
  const oldPositions = positions(before, after);
  const newPositions = positions(after, before);
  const unchanged = (key: string, old?: Entry, entry?: Entry) =>
    entry &&
    old &&
    old.value === entry.value &&
    old.parent === entry.parent &&
    oldPositions.get(key) === newPositions.get(key);
  const marks = new Map<string, "Added" | "Changed">();
  const branches = new Map<string, string>();
  const settings: DraftChange[] = [];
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
        const summary = ({ definition }: AutomationDocument) => {
          switch (key) {
            case "name": {
              return definition.name;
            }
            case "enabled": {
              return definition.enabled ? "On" : "Off";
            }
            case "conditions": {
              return definition.conditions
                ? line(
                    words.conditionCard(
                      definition.conditions,
                      [],
                      definition.triggers
                    )
                  )
                : "None";
            }
            default: {
              return Object.keys(definition[key] ?? {}).join(", ") || "None";
            }
          }
        };
        const previous = summary(saved);
        const next = summary(current);
        settings.push({
          key,
          kind: "Changed",
          ...(previous === next
            ? { label: `${name} · values changed` }
            : { label: `${name} · ${previous}`, next }),
        });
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
  const triggersChanged: DraftChange[] = [];
  const stepsChanged: DraftChange[] = [];
  for (const key of flowOrder(before, after)) {
    const entry = after.get(key);
    const rows = key.startsWith("trigger:") ? triggersChanged : stepsChanged;
    const old = before.get(key);
    if (unchanged(key, old, entry)) {
      continue;
    }
    rows.push(changeRow(key, old, entry, words));
    if (!entry) {
      continue;
    }
    const mark = old ? "Changed" : "Added";
    if (entry.node) {
      marks.set(entry.node, mark);
    } else {
      branches.set(key, mark);
    }
  }
  return {
    marks,
    branches,
    rows: [...triggersChanged, ...settings, ...stepsChanged],
  };
};
