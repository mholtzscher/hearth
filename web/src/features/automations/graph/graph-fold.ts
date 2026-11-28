import { plainStep } from "../plain-wording";
import type { Phrase, PlainFacts } from "../plain-wording";
import type {
  AutomationGraph,
  GraphItem,
  GraphNode,
  GraphSequence,
} from "./graph-model";
import { graphSteps } from "./run-overlay";

/**
 * Summary folds the graph's checks and runs of like actions into single nodes
 * that open in place; Every step draws every node. Folding only changes what is
 * drawn: it works over the same graph model.
 */
export type GraphDetail = "summary" | "every-step";

/**
 * Above this many Steps, counted in every branch, a graph opens in Summary and
 * offers the choice. The plain graph spends about 120px a Step, so 14 Steps is
 * about two 900px screens; past that the reader scrolls more than they read.
 */
export const summaryThreshold = 14;

/** Whether a graph is long enough to offer Summary, and so to open in it. */
export const offersSummary = (graph: AutomationGraph): boolean =>
  graphSteps(graph).length > summaryThreshold;

type StepNode = Extract<GraphNode, { type: "step" }>;

/**
 * Three or more Commands in a row that do the same thing to different
 * Entities: "Turn off 3 things". Same sort means the same household verb
 * with nothing after the Entity, so the verb is true of every member: the
 * wording maps one Operation and parameter value to one verb, and a phrase that
 * ends at its Entity carries no value that could differ between members.
 */
export interface ActionGroup {
  type: "group";
  /** `#group/` and the first member's id; synthetic, so never a Step id. */
  id: string;
  /** The shared verb with its trailing space, such as "Turn off ". */
  verb: string;
  members: readonly StepNode[];
}

/** A sequence item as Summary sees it: a graph item or a group of actions. */
export type FoldItem = GraphItem | ActionGroup;

export const actionGroupMinimum = 3;

/** The verb a Command's whole phrase is, when its phrase is just verb and Entity. */
const simpleVerb = (facts: PlainFacts, item: GraphItem): string | undefined => {
  if (item.type !== "step" || item.step.kind !== "command") {
    return undefined;
  }
  const phrase = plainStep(facts, item.step)?.phrase;
  const [verb, who] = phrase ?? [];
  return phrase?.length === 2 &&
    typeof verb === "string" &&
    typeof who === "object" &&
    "entity" in who
    ? verb
    : undefined;
};

/** The sequence with each run of like actions gathered into one group. */
export const groupActions = (
  facts: PlainFacts,
  sequence: GraphSequence,
  /** Exact wording names no verbs, so it groups nothing. */
  enabled = true
): FoldItem[] => {
  if (!enabled) {
    return [...sequence];
  }
  const items: FoldItem[] = [];
  let index = 0;
  while (index < sequence.length) {
    const item = sequence[index];
    const verb = simpleVerb(facts, item);
    let end = index + 1;
    if (verb !== undefined) {
      while (
        end < sequence.length &&
        simpleVerb(facts, sequence[end]) === verb
      ) {
        end += 1;
      }
    }
    if (verb !== undefined && end - index >= actionGroupMinimum) {
      const members = sequence.slice(index, end) as StepNode[];
      items.push({
        type: "group",
        id: `#group/${item.id}`,
        verb,
        members,
      });
      index = end;
    } else {
      items.push(item);
      index += 1;
    }
  }
  return items;
};

/** "Turn off 3 things": a group's one line. */
export const groupPhrase = (group: ActionGroup): string =>
  `${group.verb}${group.members.length} things`;

/** How many Steps an item holds, counting a check and everything in its sides. */
export const itemSteps = (item: FoldItem): number => {
  switch (item.type) {
    case "group": {
      return item.members.length;
    }
    case "fork": {
      const own = item.check.type === "admission" ? 0 : 1;
      return item.sides.reduce(
        (sum, side) =>
          sum + side.sequence.reduce((all, inner) => all + itemSteps(inner), 0),
        own
      );
    }
    case "step": {
      return 1;
    }
    default: {
      return 0;
    }
  }
};

/** Every node id an item draws when fully open: its own and all inside it. */
export const itemNodeIds = (item: FoldItem): string[] => {
  switch (item.type) {
    case "group": {
      return item.members.map((member) => member.id);
    }
    case "fork": {
      return [
        item.id,
        ...item.sides.flatMap((side) => side.sequence.flatMap(itemNodeIds)),
      ];
    }
    default: {
      return [item.id];
    }
  }
};

const plural = (count: number, one: string, many: string) =>
  count === 1 ? one : `${count} ${many}`;
const stepWords = (count: number) => plural(count, "1 step", "steps");

/** Lowercases a phrase's opening word, so it can sit inside a list. */
const inList = (phrase: Phrase): Phrase => {
  const [head, ...rest] = phrase;
  return typeof head === "string" && /^[A-Z][a-z]/u.test(head)
    ? [head[0].toLowerCase() + head.slice(1), ...rest]
    : phrase;
};

type Piece =
  | { kind: "phrase"; phrase: Phrase }
  | { kind: "group"; phrase: Phrase; steps: number }
  | { kind: "checks"; count: number; steps: number }
  | { kind: "steps"; count: number };

const pieceSteps = (piece: Piece) => {
  switch (piece.kind) {
    case "phrase": {
      return 1;
    }
    case "steps": {
      return piece.count;
    }
    default: {
      return piece.steps;
    }
  }
};

const piecesOf = (facts: PlainFacts, items: readonly FoldItem[]): Piece[] => {
  const pieces: Piece[] = [];
  for (const item of items) {
    const last = pieces.at(-1);
    if (item.type === "fork") {
      if (last?.kind === "checks") {
        last.count += 1;
        last.steps += itemSteps(item);
      } else {
        pieces.push({ kind: "checks", count: 1, steps: itemSteps(item) });
      }
    } else if (item.type === "group") {
      pieces.push({
        kind: "group",
        phrase: inList([groupPhrase(item)]),
        steps: itemSteps(item),
      });
    } else if (item.type === "step") {
      const wording = plainStep(facts, item.step);
      if (wording) {
        pieces.push({ kind: "phrase", phrase: inList(wording.phrase) });
      } else if (last?.kind === "steps") {
        // No household form: counted, never described in words it lacks.
        last.count += 1;
      } else {
        pieces.push({ kind: "steps", count: 1 });
      }
    }
  }
  return pieces;
};

const pieceWords = (piece: Piece): Phrase => {
  switch (piece.kind) {
    case "checks": {
      return [plural(piece.count, "one more check", "more checks")];
    }
    case "steps": {
      return [stepWords(piece.count)];
    }
    default: {
      return piece.phrase;
    }
  }
};

/** The most a side line names before it counts the rest. */
const namedMost = 3;

/**
 * What a side of a folded check does, in order and in household words: "close
 * Garage door, wait 30 seconds, then one more check (4 steps)". A long side
 * names its first two pieces and counts the rest. Nested checks are named as
 * checks, not expanded. A Step with no household wording is counted ("1 step")
 * rather than described. The total follows whenever the words do not name each
 * Step. Undefined for an empty side, whose label already says it carries on.
 * Without `plain`, it only counts.
 */
export const sideSummary = (
  facts: PlainFacts,
  sequence: GraphSequence,
  plain = true
): Phrase | undefined => {
  const items = groupActions(facts, sequence, plain).filter(
    (item) => item.type !== "stop"
  );
  if (items.length === 0) {
    return undefined;
  }
  const total = items.reduce((sum, item) => sum + itemSteps(item), 0);
  if (!plain) {
    return [stepWords(total)];
  }
  const pieces = piecesOf(facts, items);
  if (pieces.length > namedMost) {
    const shown = pieces.slice(0, namedMost - 1);
    const rest =
      total - shown.reduce((sum, piece) => sum + pieceSteps(piece), 0);
    return [
      ...joinPieces(shown.map(pieceWords), `${rest} more`),
      ` (${stepWords(total)})`,
    ];
  }
  const words = pieces.map(pieceWords);
  const namesEach = pieces.every((piece) => piece.kind === "phrase");
  const joined = joinPieces(words.slice(0, -1), words.at(-1) ?? []);
  return namesEach ? joined : [...joined, ` (${stepWords(total)})`];
};

/** "a, b, then c" */
const joinPieces = (head: readonly Phrase[], last: Phrase | string): Phrase => {
  const tail = typeof last === "string" ? [last] : last;
  if (head.length === 0) {
    return tail;
  }
  return [
    ...head.flatMap((phrase, index) =>
      index === 0 ? phrase : [", ", ...phrase]
    ),
    ", then ",
    ...tail,
  ];
};

/** Every id Summary can fold in a sequence, at any depth: checks and groups. */
export const foldableIds = (
  facts: PlainFacts,
  sequence: GraphSequence,
  groups = true
): string[] =>
  groupActions(facts, sequence, groups).flatMap((item) => {
    if (item.type === "group") {
      return [item.id];
    }
    if (item.type !== "fork") {
      return [];
    }
    const inner = item.sides.flatMap((side) =>
      foldableIds(facts, side.sequence, groups)
    );
    return item.check.type === "admission" ? inner : [item.id, ...inner];
  });

/**
 * The folds that must stay open so every target node is drawn: each check and
 * group that holds one, at any depth. A check that is itself a target stays
 * folded; its own line says what happened.
 */
export const openingFor = (
  facts: PlainFacts,
  sequence: GraphSequence,
  targets: ReadonlySet<string>,
  groups = true
): Set<string> => {
  const open = new Set<string>();
  const walk = (items: GraphSequence): boolean => {
    let holds = false;
    for (const item of groupActions(facts, items, groups)) {
      if (item.type === "group") {
        if (item.members.some((member) => targets.has(member.id))) {
          open.add(item.id);
          holds = true;
        }
      } else if (item.type === "fork") {
        const inside = item.sides
          .map((side) => walk(side.sequence))
          .some(Boolean);
        if (inside && item.check.type !== "admission") {
          open.add(item.id);
        }
        holds ||= inside || targets.has(item.id);
      } else if (targets.has(item.id)) {
        holds = true;
      }
    }
    return holds;
  };
  walk(sequence);
  return open;
};

/**
 * Where a stopped Run's unreached tail starts in one drawn sequence: after the
 * item that holds the stop, when every later item went unreached and holds at
 * least one Step. Undefined when the sequence does not hold the stop.
 */
export const unreachedTail = (
  items: readonly FoldItem[],
  stop: string,
  reached: (id: string) => boolean
): { from: number; steps: number } | undefined => {
  const at = items.findIndex((item) => itemNodeIds(item).includes(stop));
  if (at === -1) {
    return undefined;
  }
  const rest = items.slice(at + 1);
  if (rest.some((item) => itemNodeIds(item).some(reached))) {
    return undefined;
  }
  const steps = rest.reduce((sum, item) => sum + itemSteps(item), 0);
  return steps > 0 ? { from: at + 1, steps } : undefined;
};

/** The id that opens one sequence's unreached tail. */
export const tailId = (firstHidden: FoldItem) => `#tail/${firstHidden.id}`;
