import type { AutomationChanges } from "../../../api/agent";
import { applyChanges } from "../changes";
import type { Change } from "../changes";
import { automationDurationText } from "../definition-tree";
import type { AutomationDocument } from "../document";
import { describeFlow } from "./flow-model";
import type { FlowNodeData } from "./flow-model";
import type { FlowSummary, FlowWords } from "./flow-summaries";

export const focusTarget = (data?: FlowNodeData) => {
  switch (data?.kind) {
    case "start": {
      return data.trigger ? `trigger:${data.trigger.id}` : "automation";
    }
    case "admission": {
      return "automation";
    }
    case "check":
    case "step": {
      return `step:${data.step.id}`;
    }
    default: {
      break;
    }
  }
};

interface Entry {
  id: string;
  name: string;
  summary?: FlowSummary;
  value: unknown;
}
const indexFlow = (doc: AutomationDocument, words: FlowWords) => {
  const entries = new Map<string, Entry>();
  const { definition } = doc;
  for (const { id, data } of describeFlow(definition).nodes) {
    const target = focusTarget(data);
    if (!target) {
      continue;
    }
    switch (data.kind) {
      case "start": {
        if (!entries.has("automation")) {
          entries.set("automation", {
            id,
            name: "Automation settings",
            value: definition,
          });
        }
        if (data.trigger) {
          const summary = words.triggerCard(data.trigger);
          entries.set(target, {
            id,
            name: `trigger ${[summary.subject, summary.detail].filter(Boolean).join(" ")}`,
            summary,
            value: data.trigger,
          });
        }
        break;
      }
      case "admission": {
        entries.set("conditions", {
          id,
          name: "Only if",
          value: data.condition,
        });
        break;
      }
      case "check": {
        entries.set(target, {
          id,
          name: data.step.kind === "if" ? "If" : "Choose",
          summary: words.stepCard(data.step),
          value: data.step,
        });
        if (data.step.kind === "choose") {
          for (const branch of data.step.branches) {
            const title = words.conditionCard(
              branch.conditions,
              data.path,
              definition.triggers
            );
            entries.set(`branch:${data.step.id}/${branch.id}`, {
              id,
              name: `path ${title.subject}`,
              value: branch,
            });
          }
        }
        break;
      }
      case "step": {
        const { step } = data;
        entries.set(target, {
          id,
          name:
            step.kind === "delay"
              ? `Wait ${automationDurationText(step.duration_ms)}`
              : words.step(step),
          summary: words.stepCard(step),
          value: step,
        });
        break;
      }
      default: {
        break;
      }
    }
  }
  return entries;
};

const destinationName = (
  change: Extract<Change, { op: "move" | "insert" }>,
  entries: Map<string, Entry>
) => {
  const { at } = change;
  if ("into" in at) {
    const [owner, arm] = at.into.split("/");
    const container =
      entries.get(at.into)?.name ??
      (arm ? `${entries.get(owner)?.name ?? owner} · ${arm}` : owner);
    return `at the ${at.position} of ${container}`;
  }
  const anchor = "after" in at ? at.after : at.before;
  return `${"after" in at ? "after" : "before"} ${entries.get(anchor)?.name ?? anchor}`;
};

const changeTarget = (change: Change) => {
  if (change.op !== "insert") {
    if (
      change.target === "automation" &&
      "pointer" in change &&
      change.pointer?.split("/")[1] === "conditions"
    ) {
      return "conditions";
    }
    return change.target;
  }
  const { value, at } = change;
  if (!value || typeof value !== "object" || !("id" in value)) {
    return "automation";
  }
  if ("into" in at) {
    if (at.into.endsWith("/branches")) {
      return `branch:${at.into.slice(5, -9)}/${value.id}`;
    }
    return `${at.into === "triggers" ? "trigger" : "step"}:${value.id}`;
  }
  const anchor = "after" in at ? at.after : at.before;
  return anchor.startsWith("branch:")
    ? `${anchor.split("/")[0]}/${value.id}`
    : `${anchor.split(":")[0]}:${value.id}`;
};

const fieldValue = (entry: Entry | undefined, path: string[]) => {
  let value = entry?.value;
  for (const key of path) {
    if (!value || typeof value !== "object" || !Object.hasOwn(value, key)) {
      return;
    }
    value = (value as Record<string, unknown>)[key];
  }
  return value;
};

const display = (value: unknown, key: string) => {
  if (value === undefined) {
    return "Not set";
  }
  if (key === "duration_ms" && typeof value === "number") {
    return automationDurationText(value);
  }
  if (typeof value === "string") {
    return value;
  }
  return JSON.stringify(value);
};

const fields = (value: unknown): Record<string, unknown> =>
  value && typeof value === "object"
    ? Object.fromEntries(Object.entries(value))
    : {};
const replacementLabel = (name: string, before: unknown, after: unknown) => {
  const old = fields(before);
  const next = fields(after);
  const changed = Object.keys({ ...old, ...next }).filter(
    (key) => JSON.stringify(old[key]) !== JSON.stringify(next[key])
  );
  if (!changed.length) {
    return name;
  }
  return `${name}: ${changed.map((key) => `${key.replaceAll("_", " ")} ${display(old[key], key)} → ${display(next[key], key)}`).join("; ")}`;
};

const summaryText = ({ subject, detail }: FlowSummary) =>
  [subject, detail].filter(Boolean).join(" ");

const summaryChange = (target: string, previous?: Entry, current?: Entry) => {
  const old = previous?.summary;
  const next = current?.summary;
  if (!old || !next) {
    return;
  }
  const before = summaryText(old);
  const after = summaryText(next);
  if (before === after) {
    return;
  }
  if (target.startsWith("trigger:")) {
    return `When: ${before} → ${after}`;
  }
  if (old.subject === next.subject && old.detail && next.detail) {
    const prefix = old.detail.slice(0, old.detail.indexOf(" to ") + 4);
    if (prefix.startsWith("Set ") && next.detail.startsWith(prefix)) {
      const value = (detail: string) =>
        detail.slice(prefix.length).replace(" %", "%");
      return `${old.subject}: ${value(old.detail)} → ${value(next.detail)}`;
    }
    return `${old.subject}: ${old.detail} → ${next.detail}`;
  }
  return `${before} → ${after}`;
};

const describe = (
  change: Change,
  target: string,
  before: Map<string, Entry>,
  after: Map<string, Entry>
) => {
  const old = before.get(target);
  const next = after.get(target);
  const name = old?.name ?? next?.name ?? target.replace(":", " ");
  if (change.op === "insert" || change.op === "move") {
    return `${change.op === "insert" ? "Added" : "Moved"} ${name} ${destinationName(change, new Map([...before, ...after]))}`;
  }
  if (change.pointer === undefined) {
    return `Removed ${name}`;
  }
  if (change.op === "set" && change.pointer !== "/duration_ms") {
    const label = summaryChange(target, old, next);
    if (label) {
      return label;
    }
  }
  if (change.op === "set" && !change.pointer) {
    return replacementLabel(name, old?.value, change.value);
  }
  const path = change.pointer
    .split("/")
    .slice(target === "conditions" ? 2 : 1)
    .map((token) => token.replaceAll("~1", "/").replaceAll("~0", "~"));
  const key = path.at(-1) ?? "conditions";
  const label =
    key === "duration_ms" ? "Wait" : `${name} · ${key.replaceAll("_", " ")}`;
  const value = change.op === "set" ? change.value : undefined;
  return `${label}: ${display(fieldValue(old, path), key)} → ${display(value, key)}`;
};

export const reviewChanges = (
  base: AutomationDocument,
  review: AutomationChanges,
  excluded: Set<Change>,
  words: FlowWords
) => {
  const all = applyChanges(base, review.changes);
  const included = review.changes.filter((change) => !excluded.has(change));
  const selected =
    included.length === review.changes.length
      ? all
      : applyChanges(base, included);
  const before = indexFlow(base, words);
  const after = indexFlow(selected.document, words);
  const complete = selected === all ? after : indexFlow(all.document, words);
  const marks = new Map<string, "Added" | "Changed">();
  const branches = new Map<string, string>();
  for (const [target, entry] of after) {
    if (target === "automation") {
      continue;
    }
    const old = before.get(target);
    if (old && JSON.stringify(old.value) === JSON.stringify(entry.value)) {
      continue;
    }
    const mark = old ? "Changed" : "Added";
    if (target.startsWith("branch:")) {
      branches.set(target, mark);
    } else {
      marks.set(entry.id, mark);
    }
  }
  const rows = review.changes.map((change, i) => {
    const target = changeTarget(change);
    const checked = !excluded.has(change);
    const outcome = checked
      ? selected.outcomes[included.indexOf(change)]
      : all.outcomes[i];
    const id = after.get(target)?.id;
    if (
      checked &&
      outcome.applied &&
      id &&
      (target === "automation" || change.op === "move")
    ) {
      marks.set(id, "Changed");
    }
    // A second field on this node must not borrow the first field's summary.
    const shared =
      change.op === "set" &&
      review.changes.some(
        (other) => other !== change && changeTarget(other) === target
      );
    let proposed = checked ? after : complete;
    if (shared) {
      proposed = indexFlow(applyChanges(base, [change]).document, words);
    }
    return {
      change,
      key: `${review.artifact_id}:${i}`,
      target,
      id,
      checked,
      outcome,
      label: describe(change, target, before, proposed),
    };
  });
  return { all, selected, rows, marks, branches, summary: review.summary };
};
