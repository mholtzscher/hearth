import { describe, expect, it } from "vitest";

import {
  goodnightDocument,
  graphEntities,
  hallwayDocument,
} from "../../../../.storybook/automation-graph-fixtures";
import type { AutomationDefinition, AutomationStep } from "../../../api/types";
import { phraseText } from "../plain-run-wording";
import type { PlainFacts } from "../plain-wording";
import {
  foldableIds,
  groupActions,
  groupPhrase,
  offersSummary,
  openingFor,
  sideSummary,
  summaryThreshold,
  unreachedTail,
} from "./graph-fold";
import { describeAutomationGraph } from "./graph-model";
import type { GraphFork, GraphSequence } from "./graph-model";

const facts: PlainFacts = {
  entity: (id) => graphEntities.find((entity) => entity.id === id),
  destinationName: () => "Household",
};
const goodnight = describeAutomationGraph(goodnightDocument.definition);

/** The fork with `id`, at any depth. */
const forkOf = (sequence: GraphSequence, id: string): GraphFork | undefined => {
  for (const item of sequence) {
    if (item.type === "fork") {
      if (item.id === id) {
        return item;
      }
      for (const side of item.sides) {
        const found = forkOf(side.sequence, id);
        if (found) {
          return found;
        }
      }
    }
  }
  return undefined;
};
const sideOf = (fork: string, side: string) =>
  forkOf(goodnight.sequence, fork)?.sides.find((each) => each.id === side)
    ?.sequence ?? [];
const words = (sequence: GraphSequence, plain = true) => {
  const summary = sideSummary(facts, sequence, plain);
  return (
    summary &&
    phraseText(
      summary,
      (id) => facts.entity(id)?.name,
      () => "Porch light off"
    )
  );
};
const steps = (list: AutomationStep[]) =>
  describeAutomationGraph({
    name: "Test",
    enabled: true,
    triggers: [],
    steps: list,
  } satisfies AutomationDefinition).sequence.filter(
    (item) => item.type === "step" || item.type === "fork"
  );
const wait = (id: string): AutomationStep => ({
  id,
  kind: "delay",
  duration_ms: 1000,
});
/** A Command on one of the story Entities, by its number. */
const command = (
  id: string,
  entity: number,
  parameters: Record<string, unknown>
): AutomationStep => ({
  id,
  kind: "command",
  entity_id: graphEntities.find((each) => each.id.endsWith(String(entity)))
    ?.id as string,
  operation: "set",
  parameters,
});

/** A plan of `count` one-second Waits. */
const waits = (count: number) =>
  describeAutomationGraph({
    name: "Waits",
    enabled: true,
    triggers: [],
    steps: Array.from({ length: count }, (_, index) => wait(`w${index}`)),
  });

describe(offersSummary, () => {
  it("offers Summary only above the threshold", () => {
    expect(offersSummary(goodnight)).toBeTruthy();
    expect(
      offersSummary(describeAutomationGraph(hallwayDocument.definition))
    ).toBeFalsy();
    expect(offersSummary(waits(summaryThreshold))).toBeFalsy();
    expect(offersSummary(waits(summaryThreshold + 1))).toBeTruthy();
  });
});

describe(groupActions, () => {
  it("gathers three like actions in a row into one group", () => {
    const groups = groupActions(facts, goodnight.sequence).filter(
      (item) => item.type === "group"
    );
    expect(groups.map((group) => [group.id, groupPhrase(group)])).toStrictEqual(
      [["#group/living-off", "Turn off 3 things"]]
    );
  });

  it.each([
    [
      "two in a row",
      [
        command("a", 707, { value: false }),
        command("b", 708, { value: false }),
      ],
    ],
    [
      "different verbs",
      [
        command("a", 707, { value: false }),
        command("b", 708, { value: true }),
        command("c", 709, { value: false }),
      ],
    ],
    [
      "phrases that carry a value after the Entity",
      [
        command("a", 711, { value: 40 }),
        command("b", 711, { value: 40 }),
        command("c", 711, { value: 40 }),
      ],
    ],
  ])("does not group %s", (_, list) => {
    expect(
      groupActions(facts, steps(list)).some((item) => item.type === "group")
    ).toBeFalsy();
  });

  it("groups nothing in exact wording", () => {
    expect(
      groupActions(facts, goodnight.sequence, false).some(
        (item) => item.type === "group"
      )
    ).toBeFalsy();
  });
});

describe(sideSummary, () => {
  it.each([
    [
      "garage-open",
      "garage-open/then",
      "close Garage door, wait 30 seconds, then one more check (4 steps)",
    ],
    [
      "lock-check",
      "lock-check/then",
      "tell Household: “The front door did not lock.”",
    ],
    [
      "guest-mode",
      "guest-mode/else",
      "turn off Hallway light, then one more check (3 steps)",
    ],
    // A Function has no household wording: counted, not described.
    [
      "windows-open",
      "windows-open/then",
      "1 step, then one more check (5 steps)",
    ],
  ])("sums up %s's side %s", (fork, side, expected) => {
    expect(words(sideOf(fork, side))).toBe(expected);
  });

  it("keeps a single worded Step whole, values included", () => {
    expect(words(sideOf("heating", "heating/default"))).toMatch(
      /^set Thermostat to heat at 17\s°C and cool at 24\s°C$/u
    );
  });

  it("says nothing for an empty side, whose label says it carries on", () => {
    expect(words(sideOf("garage-open", "garage-open/else"))).toBeUndefined();
  });

  it("names the first two pieces of a long side and counts the rest", () => {
    expect(words(steps(["a", "b", "c", "d", "e"].map(wait)))).toBe(
      "wait 1 second, wait 1 second, then 3 more (5 steps)"
    );
  });

  it("names a group of like actions and counts its Steps", () => {
    expect(
      words(
        steps([
          command("a", 707, { value: false }),
          command("b", 708, { value: false }),
          command("c", 709, { value: false }),
          wait("d"),
        ])
      )
    ).toBe("turn off 3 things, then wait 1 second (4 steps)");
  });

  it("only counts in exact wording", () => {
    expect(words(sideOf("garage-open", "garage-open/then"), false)).toBe(
      "4 steps"
    );
  });
});

describe(foldableIds, () => {
  it("lists every check and group, but never the admission check", () => {
    expect(foldableIds(facts, goodnight.sequence)).toStrictEqual([
      "lock-check",
      "garage-open",
      "garage-still-open",
      "#group/living-off",
      "heating",
      "guest-mode",
      "porch-on",
      "windows-open",
      "rain-expected",
      "heavy-rain",
    ]);
  });
});

describe(openingFor, () => {
  it.each([
    ["a Step inside a check", ["garage-wait"], ["garage-open"]],
    [
      "a Step two checks down",
      ["garage-alert"],
      ["garage-open", "garage-still-open"],
    ],
    ["an action in a group", ["kitchen-off"], ["#group/living-off"]],
    ["a check that failed itself", ["garage-open"], []],
    ["a Step on the main line", ["lock"], []],
  ])("opens down to %s", (_, targets, expected) => {
    expect(
      openingFor(facts, goodnight.sequence, new Set(targets))
    ).toStrictEqual(new Set(expected));
  });
});

describe(unreachedTail, () => {
  const main = groupActions(facts, goodnight.sequence);
  const before = new Set(["#start", "#admission", "mark", "lock"]);

  it("folds everything after the stop when none of it was reached", () => {
    expect(unreachedTail(main, "lock", (id) => before.has(id))).toStrictEqual({
      from: 4,
      steps: 28,
    });
  });

  it("folds nothing when a later item was reached", () => {
    expect(
      unreachedTail(main, "lock", (id) => before.has(id) || id === "settle")
    ).toBeUndefined();
  });

  it("folds nothing in a sequence that does not hold the stop", () => {
    expect(
      unreachedTail(
        sideOf("garage-open", "garage-open/then"),
        "lock",
        () => false
      )
    ).toBeUndefined();
  });

  it("finds the stop inside a check and folds that level's rest", () => {
    const side = groupActions(facts, sideOf("garage-open", "garage-open/then"));
    expect(
      unreachedTail(side, "garage-wait", (id) =>
        ["close-garage", "garage-wait"].includes(id)
      )
    ).toStrictEqual({ from: 2, steps: 2 });
  });
});
