import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, waitFor } from "storybook/test";

import {
  branchingBasics,
  checkAsLastStep,
  checkFirst,
  checkThenMoreSteps,
  checkUnderOnlyIf,
  chooseDefault,
  chooseFirstBranch,
  chooseInsideIf,
  chooseLaterBranch,
  chooseNothingMatched,
  chooseWithDefault,
  chooseWithOneBranch,
  chooseWithoutDefault,
  chooseWithThreeBranches,
  deepestNesting,
  entityEventTrigger,
  everyStepKind,
  heldStateTrigger,
  ifInsideChoose,
  ifInsideIf,
  ifInsideIfInnerNo,
  ifInsideIfOuterNo,
  ifOnExpression,
  ifOnGroup,
  ifOnTrigger,
  ifWithElse,
  ifWithElseNo,
  ifWithElseYes,
  ifWithoutElse,
  ifWithoutElseNo,
  ifWithoutElseYes,
  noTriggers,
  onlyIf,
  onlyIfGroup,
  runAnother,
  scheduleTrigger,
  severalTriggers,
  stateChangeTrigger,
  stateTransitionTrigger,
  stepsInSequence,
  waitBetweenSteps,
} from "../../../../.storybook/automation-basics-fixtures";
import { automationGraphHandlers } from "../../../../.storybook/automation-graph-fixtures";
import { expectNoHorizontalOverflow } from "../../../../.storybook/play";
import { AutomationGraph } from "./automation-graph";

const meta = {
  title: "Components/AutomationGraph/Basics",
  component: AutomationGraph,
  tags: ["ai-generated"],
  decorators: [
    (Story) => (
      <div className="max-tablet:px-5 px-7 py-6">
        <Story />
      </div>
    ),
  ],
  args: { document: scheduleTrigger, detail: "every-step", headingLevel: 2 },
  beforeEach: ({ msw }) => {
    msw.use(...automationGraphHandlers());
  },
  parameters: {
    docs: {
      description: {
        component:
          "One control-flow construct per story, each the smallest real Automation that shows it, drawn at All steps in plain wording. The Examples group holds realistic Automations.",
      },
    },
  },
} satisfies Meta<typeof AutomationGraph>;
export default meta;
type Story = StoryObj<typeof meta>;

const phone = { viewport: { value: "phone", isRotated: false } };

// What the plays read: nodes, forks, their sides and the colour of the path.

const nodes = (canvasElement: HTMLElement) =>
  [
    ...canvasElement.querySelectorAll<HTMLElement>('[data-slot="graph-node"]'),
  ].map((node) => node.dataset.kind);
const forkOf = (canvasElement: HTMLElement, id: string) => {
  const found = canvasElement.querySelector<HTMLElement>(
    `[data-slot="graph-fork"][data-fork-id="${id}"]`
  );
  if (!found) {
    throw new Error(`No fork ${id}`);
  }
  return found;
};
/** A fork's own sides, not those of forks nested inside them. */
const sidesOf = (fork: HTMLElement) =>
  [
    ...fork.querySelectorAll<HTMLElement>('[data-slot="graph-fork-side"]'),
  ].filter((side) => side.closest('[data-slot="graph-fork"]') === fork);
const sideLabels = (fork: HTMLElement) =>
  sidesOf(fork).map((side) =>
    // The Only if's sides are their own labels.
    (
      side.querySelector('[data-slot="graph-fork-side-label"]') ?? side
    ).textContent?.replace(/^(?:Taken|Not taken): /u, "")
  );
const sideById = (canvasElement: HTMLElement, id: string) => {
  const found = canvasElement.querySelector<HTMLElement>(
    `[data-slot="graph-fork-side"][data-side-id="${id}"]`
  );
  if (!found) {
    throw new Error(`No side ${id}`);
  }
  return found;
};
/** Waits for Entity names, so the play reads the plain wording, not ids. */
const wordsReady = (canvasElement: HTMLElement) =>
  waitFor(() => {
    expect(
      canvasElement.querySelector('[data-slot="graph-node"] a')
    ).not.toBeNull();
    expect(canvasElement.textContent).not.toMatch(/ent_0/u);
  });
const startText = (canvasElement: HTMLElement) =>
  canvasElement.querySelector(
    '[data-node-id="#start"] [data-slot="graph-node-text"]'
  )?.textContent;

/** The path's orange, read from a connector the Run took. */
const pathColor = (canvasElement: HTMLElement) => {
  const taken = canvasElement.querySelector(
    '[data-slot="graph-sequence-item"][data-taken="taken"]:not(:first-child)'
  );
  if (!taken) {
    throw new Error("No taken connector");
  }
  return getComputedStyle(taken, "::before").backgroundColor;
};
/** The colour of a side's line back down to the rejoin, or its drop when it has Steps. */
const sideLine = (side: HTMLElement) => {
  // Only this side's own pieces, never those of a fork nested inside it.
  const piece =
    side.querySelector(':scope > [data-slot="graph-fork-tail"]') ??
    side.querySelector(':scope > [data-slot="graph-fork-split"]');
  return piece ? getComputedStyle(piece).backgroundColor : "";
};
/**
 * Pins one way through a fork: which side the Run took, that it is drawn as
 * the path, and that every other side is not.
 */
const expectTaken = async (
  canvasElement: HTMLElement,
  forkId: string,
  takenId: string
) => {
  await waitFor(() =>
    expect(
      canvasElement.querySelector('[data-slot="automation-graph-summary"]')
    ).not.toBeNull()
  );
  const orange = pathColor(canvasElement);
  const sides = sidesOf(forkOf(canvasElement, forkId));
  await expect(
    sides.map((side) => [
      side.dataset.sideId,
      side.dataset.taken,
      sideLine(side) === orange,
    ])
  ).toStrictEqual(
    sides.map((side) => {
      const taken = side.dataset.sideId === takenId;
      return [side.dataset.sideId, taken ? "taken" : "not-taken", taken];
    })
  );
};

// How it starts

/** A schedule: the start reads it as a household clock time. */
export const ScheduleTrigger: Story = {
  name: "Schedule Trigger",
  args: { document: scheduleTrigger },
  play: async ({ canvas, canvasElement }) => {
    await expect(
      await canvas.findByText(/^Every day at 6:00\sPM$/u)
    ).toBeVisible();
    await expect(nodes(canvasElement)).toStrictEqual([
      "start",
      "action",
      "end",
    ]);
  },
};

/** An Observation: the Entity's State becomes a value. */
export const StateChangeTrigger: Story = {
  name: "State change Trigger",
  args: { document: stateChangeTrigger },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(startText(canvasElement)).toMatch(/^Motion \(Porch sensor\)/u);
  },
};

/** An Observation that also names the value it changed from. */
export const StateChangeFromAValue: Story = {
  name: "State change from a value",
  args: { document: stateTransitionTrigger },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(startText(canvasElement)).toMatch(
      /^Contact \(Bedroom window\)/u
    );
  },
};

/** An Entity Event, such as a button press. */
export const DeviceEventTrigger: Story = {
  name: "Device event Trigger",
  args: { document: entityEventTrigger },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(startText(canvasElement)).toMatch(/single press/u);
  },
};

/** A held State: the value stays for a while before the Run starts. */
export const HeldStateTrigger: Story = {
  name: "Held State Trigger",
  args: { document: heldStateTrigger },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(startText(canvasElement)).toMatch(/5 minutes/u);
  },
};

/** Several Triggers: any one starts a Run; the start lists them joined by "Or". */
export const SeveralTriggers: Story = {
  name: "Several Triggers",
  args: { document: severalTriggers },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    const items = canvasElement.querySelectorAll('[data-node-id="#start"] li');
    await expect(items).toHaveLength(3);
    await expect(items[1]).toHaveTextContent(/^Or /u);
    await expect(items[2]).toHaveTextContent(/^Or /u);
  },
};

/** No Triggers: it runs only when someone starts it or another Automation runs it. */
export const NoTriggers: Story = {
  name: "No Triggers",
  args: { document: noTriggers },
  play: async ({ canvas }) => {
    await expect(
      canvas.getByText(
        "Only when someone starts it, or another Automation runs it"
      )
    ).toBeVisible();
  },
};

// Whether it runs at all

/** One State check before anything runs; "No" ends in a short stub. */
export const OnlyIf: Story = {
  name: "Only if",
  args: { document: onlyIf },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(sideLabels(forkOf(canvasElement, "#admission"))).toStrictEqual(
      ["Yes", "No: nothing happens"]
    );
  },
};

/** An Only if made of all of, any of and not, with one group inside another. */
export const OnlyIfWithAGroup: Story = {
  name: "Only if with a group",
  args: { document: onlyIfGroup },
  play: async ({ canvas, canvasElement }) => {
    await wordsReady(canvasElement);
    const check = forkOf(canvasElement, "#admission").querySelector(
      '[data-slot="graph-node-text"]'
    );
    // All of these, a nested any as "or" in brackets, and a not.
    await expect(check).toHaveTextContent(/^All of these: /u);
    await expect(check).toHaveTextContent(/ or Guest mode/u);
    await expect(check).toHaveTextContent(/is not on/u);
    await expect(canvas.getByText(/All of these/u)).toBeVisible();
  },
};

// Straight line

/** Three plain actions, one after another. */
export const StepsInSequence: Story = {
  name: "Steps in sequence",
  args: { document: stepsInSequence },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(nodes(canvasElement)).toStrictEqual([
      "start",
      "action",
      "action",
      "action",
      "end",
    ]);
  },
};

/** A Wait between two actions. */
export const WaitBetweenSteps: Story = {
  name: "Wait between Steps",
  args: { document: waitBetweenSteps },
  play: async ({ canvas, canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(canvas.getByText("Wait 2 minutes")).toBeVisible();
    await expect(nodes(canvasElement)).toStrictEqual([
      "start",
      "action",
      "wait",
      "action",
      "end",
    ]);
  },
};

// Branching

/** If without Else: Yes has a Step; No is a bypass that carries on. */
export const IfWithoutElse: Story = {
  name: "If without Else",
  args: { document: ifWithoutElse },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    const fork = forkOf(canvasElement, "dark");
    await expect(sideLabels(fork)).toStrictEqual(["Yes", "No: carry on"]);
    await expect(sideById(canvasElement, "dark/else")).toHaveAttribute(
      "data-bypass",
      "true"
    );
  },
};

/** If with Else: both sides have a Step and rejoin before the next one. */
export const IfWithElse: Story = {
  name: "If with Else",
  args: { document: ifWithElse },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(sideLabels(forkOf(canvasElement, "dark"))).toStrictEqual([
      "Yes",
      "No",
    ]);
    await expect(
      sidesOf(forkOf(canvasElement, "dark")).every(
        (side) => !side.dataset.bypass
      )
    ).toBeTruthy();
  },
};

/** An If whose Condition is a group of all of, any of and not. */
export const IfOnAGroup: Story = {
  name: "If on a group",
  args: { document: ifOnGroup },
  play: async ({ canvas, canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(sideLabels(forkOf(canvasElement, "ready"))).toStrictEqual([
      "Yes",
      "No: carry on",
    ]);
    await expect(canvas.getByText(/All of these/u)).toBeVisible();
  },
};

/** An If on which Trigger started the Run. */
export const IfOnWhichTrigger: Story = {
  name: "If on which Trigger started it",
  args: { document: ifOnTrigger },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(
      forkOf(canvasElement, "by-button").querySelector(
        '[data-slot="graph-node-text"]'
      )
    ).toHaveTextContent(/press/u);
    await expect(sideLabels(forkOf(canvasElement, "by-button"))).toStrictEqual([
      "Yes",
      "No",
    ]);
  },
};

/** An If on an expression, which has no plain form and shows exactly. */
export const IfOnAnExpression: Story = {
  name: "If on an expression",
  args: { document: ifOnExpression },
  play: async ({ canvas, canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(canvas.getByText("vars.late")).toBeVisible();
  },
};

/** Choose with one branch and no Default: it reads like an If without Else. */
export const ChooseWithOneBranch: Story = {
  name: "Choose with one branch",
  args: { document: chooseWithOneBranch },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    const labels = sideLabels(forkOf(canvasElement, "light"));
    await expect(labels).toHaveLength(2);
    await expect(labels[1]).toBe("Otherwise: carry on");
    await expect(sideById(canvasElement, "light/default")).toHaveAttribute(
      "data-bypass",
      "true"
    );
  },
};

/** Choose with two branches and a Default, in their order. */
export const ChooseWithDefault: Story = {
  name: "Choose with Default",
  args: { document: chooseWithDefault },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    const labels = sideLabels(forkOf(canvasElement, "light"));
    await expect(labels).toHaveLength(3);
    await expect(labels[0]).toMatch(
      /^If Illuminance \(Porch sensor\) is below 2/u
    );
    await expect(labels[1]).toMatch(/is below 10/u);
    await expect(labels[2]).toBe("Otherwise");
  },
};

/** Choose with no Default: when nothing matches it carries on. */
export const ChooseWithoutDefault: Story = {
  name: "Choose without Default",
  args: { document: chooseWithoutDefault },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    const labels = sideLabels(forkOf(canvasElement, "light"));
    await expect(labels).toHaveLength(3);
    await expect(labels[2]).toBe("Otherwise: carry on");
  },
};

/** Choose with three branches and a Default. */
export const ChooseWithThreeBranches: Story = {
  name: "Choose with three branches",
  args: { document: chooseWithThreeBranches },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(sideLabels(forkOf(canvasElement, "light"))).toHaveLength(4);
  },
};

/** An If inside the Yes side of another If. */
export const IfInsideIf: Story = {
  name: "If inside If",
  args: { document: ifInsideIf },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    const inner = forkOf(canvasElement, "dark");
    await expect(
      inner.parentElement?.closest('[data-slot="graph-fork-side"]')
    ).toHaveAttribute("data-side-id", "door/then");
  },
};

/** A Choose inside the Yes side of an If. */
export const ChooseInsideIf: Story = {
  name: "Choose inside If",
  args: { document: chooseInsideIf },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(
      forkOf(canvasElement, "light").parentElement?.closest(
        '[data-slot="graph-fork-side"]'
      )
    ).toHaveAttribute("data-side-id", "door/then");
  },
};

/** An If inside a Choose branch. */
export const IfInsideAChooseBranch: Story = {
  name: "If inside a Choose branch",
  args: { document: ifInsideChoose },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(
      forkOf(canvasElement, "guests-home").parentElement?.closest(
        '[data-slot="graph-fork-side"]'
      )
    ).toHaveAttribute("data-side-id", "light/branch/dim");
  },
};

/** Seven checks inside each other: the deepest Core accepts. */
export const DeepestNesting: Story = {
  name: "Deepest nesting",
  args: { document: deepestNesting },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(
      canvasElement.querySelectorAll('[data-slot="graph-fork"]')
    ).toHaveLength(7);
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** A check as the last Step: its sides meet at the end. */
export const CheckAsTheLastStep: Story = {
  name: "Check as the last Step",
  args: { document: checkAsLastStep },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(nodes(canvasElement).at(-1)).toBe("end");
    await expect(sideLabels(forkOf(canvasElement, "dark"))).toStrictEqual([
      "Yes",
      "No: carry on",
    ]);
  },
};

/** A check followed by more Steps: its sides rejoin before them. */
export const CheckFollowedByMoreSteps: Story = {
  name: "Check followed by more Steps",
  args: { document: checkThenMoreSteps },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(nodes(canvasElement)).toStrictEqual([
      "start",
      "action",
      "check",
      "action",
      "action",
      "action",
      "end",
    ]);
  },
};

/** A check as the first Step, straight under the start. */
export const CheckAsTheFirstStep: Story = {
  name: "Check as the first Step",
  args: { document: checkFirst },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(nodes(canvasElement).slice(0, 2)).toStrictEqual([
      "start",
      "check",
    ]);
  },
};

/** A check straight under the Only if's stub. */
export const CheckRightUnderOnlyIf: Story = {
  name: "Check right under Only if",
  args: { document: checkUnderOnlyIf },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(nodes(canvasElement).slice(0, 3)).toStrictEqual([
      "start",
      "check",
      "check",
    ]);
  },
};

// Leaving the Automation

/** Running another Automation: the parent waits for it, then carries on. */
export const RunAnotherAutomation: Story = {
  name: "Run another Automation",
  args: { document: runAnother },
  play: async ({ canvas, canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(
      await canvas.findByRole("link", { name: "Porch light off" })
    ).toBeVisible();
    await expect(nodes(canvasElement)).toStrictEqual([
      "start",
      "action",
      "automation",
      "action",
      "end",
    ]);
  },
};

// Steps on the line

/** Each kind of Step side by side, with initial variables on the start. */
export const EveryKindOfStep: Story = {
  name: "Every kind of Step",
  args: { document: everyStepKind },
  play: async ({ canvas, canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(nodes(canvasElement)).toStrictEqual([
      "start",
      "action",
      "wait",
      "message",
      "data",
      "data",
      "data",
      "end",
    ]);
    await expect(canvas.getByText(/routine/u)).toBeVisible();
  },
};

/** The branching basics stacked at phone width: each fork's sides fall under one rail. */
export const BranchingOnAPhone: Story = {
  name: "Branching on a phone",
  args: { document: branchingBasics },
  globals: phone,
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    const rails = [
      ...canvasElement.querySelectorAll('[data-slot="graph-fork-rail"]'),
    ].filter((rail) => getComputedStyle(rail).display !== "none");
    await expect(rails).toHaveLength(3);
    await expectNoHorizontalOverflow(canvasElement);
  },
};

// Runs: every way through each branching construct.

export const RunIfWithoutElseYes: Story = {
  name: "Run · If without Else · Yes",
  args: { document: ifWithoutElse, historyEntry: ifWithoutElseYes },
  play: async ({ canvasElement }) => {
    await expectTaken(canvasElement, "dark", "dark/then");
  },
};

/** The bypass taken: the line goes straight past the check's Yes side. */
export const RunIfWithoutElseNo: Story = {
  name: "Run · If without Else · No",
  args: { document: ifWithoutElse, historyEntry: ifWithoutElseNo },
  play: async ({ canvasElement }) => {
    await expectTaken(canvasElement, "dark", "dark/else");
  },
};

export const RunIfWithElseYes: Story = {
  name: "Run · If with Else · Yes",
  args: { document: ifWithElse, historyEntry: ifWithElseYes },
  play: async ({ canvasElement }) => {
    await expectTaken(canvasElement, "dark", "dark/then");
  },
};

export const RunIfWithElseNo: Story = {
  name: "Run · If with Else · No",
  args: { document: ifWithElse, historyEntry: ifWithElseNo },
  play: async ({ canvasElement }) => {
    await expectTaken(canvasElement, "dark", "dark/else");
  },
};

export const RunChooseFirstBranch: Story = {
  name: "Run · Choose · first branch",
  args: { document: chooseWithThreeBranches, historyEntry: chooseFirstBranch },
  play: async ({ canvasElement }) => {
    await expectTaken(canvasElement, "light", "light/branch/very-dark");
  },
};

export const RunChooseLaterBranch: Story = {
  name: "Run · Choose · a later branch",
  args: { document: chooseWithThreeBranches, historyEntry: chooseLaterBranch },
  play: async ({ canvasElement }) => {
    await expectTaken(canvasElement, "light", "light/branch/dusk");
  },
};

export const RunChooseDefault: Story = {
  name: "Run · Choose · Default",
  args: { document: chooseWithThreeBranches, historyEntry: chooseDefault },
  play: async ({ canvasElement }) => {
    await expectTaken(canvasElement, "light", "light/default");
  },
};

/** Nothing matched and there is no Default: the bypass is the path. */
export const RunChooseNothingMatched: Story = {
  name: "Run · Choose · nothing matched",
  args: { document: chooseWithoutDefault, historyEntry: chooseNothingMatched },
  play: async ({ canvasElement }) => {
    await expectTaken(canvasElement, "light", "light/default");
  },
};

/** Outer Yes, inner No: the path goes into the outer Yes and past the inner check. */
export const RunIfInsideIfInnerNo: Story = {
  name: "Run · If inside If · inner No",
  args: { document: ifInsideIf, historyEntry: ifInsideIfInnerNo },
  play: async ({ canvasElement }) => {
    await expectTaken(canvasElement, "door", "door/then");
    await expectTaken(canvasElement, "dark", "dark/else");
  },
};

/** Outer No: the inner check is never reached and stays off the path. */
export const RunIfInsideIfOuterNo: Story = {
  name: "Run · If inside If · outer No",
  args: { document: ifInsideIf, historyEntry: ifInsideIfOuterNo },
  play: async ({ canvasElement }) => {
    await expectTaken(canvasElement, "door", "door/else");
    await expect(
      canvasElement.querySelector('[data-node-id="dark"]')
    ).toHaveAttribute("data-state", "not-reached");
  },
};
