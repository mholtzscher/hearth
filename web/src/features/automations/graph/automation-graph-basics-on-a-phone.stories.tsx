import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect } from "storybook/test";

import {
  branchingBasics,
  checkAsLastStep,
  checkFirst,
  checkUnderOnlyIf,
  chooseWithOneBranch,
  ifInsideIf,
  ifInsideIfInnerNo,
  ifInsideIfStoppedInside,
  ifWithoutElse,
  ifWithoutElseNo,
  ifWithoutElseYes,
} from "../../../../.storybook/automation-basics-fixtures";
import { expectNoHorizontalOverflow } from "../../../../.storybook/play";
import { AutomationGraph } from "./automation-graph";
import {
  expectLaneFork,
  graphMeta,
  laneTaken,
  node,
  pathDrawn,
  phone,
  smallPhone,
  wordsReady,
} from "./graph-story-helpers";

const meta = {
  title: "Components/Automations/Graph/Basics/On a phone",
  component: AutomationGraph,
  tags: ["ai-generated"],
  decorators: graphMeta.decorators,
  args: { document: ifWithoutElse, detail: "every-step", headingLevel: 2 },
  beforeEach: graphMeta.beforeEach,
  globals: phone,
  parameters: {
    docs: {
      description: {
        component:
          "Checks at phone width. A check with Steps on one side keeps its fork: the Steps stay on the line and the empty side runs down a lane on the right. A check with Steps on two or more sides stacks its sides under a rail.",
      },
    },
  },
} satisfies Meta<typeof AutomationGraph>;
export default meta;
type Story = StoryObj<typeof meta>;

/** Where an empty side's lane runs: the right edge of its line. */
const laneRight = (canvasElement: HTMLElement, sideId: string) =>
  canvasElement
    .querySelector(`[data-side-id="${sideId}"] > [data-slot="graph-fork-lane"]`)
    ?.getBoundingClientRect().right ?? Number.NaN;

/** If without Else: the action stays on the line and "No" goes around it. */
export const IfWithoutElse: Story = {
  name: "If without Else",
  args: { document: ifWithoutElse },
  play: async ({ canvasElement }) => {
    await expectLaneFork(canvasElement, "dark");
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** Choose with one branch and no Default: drawn like an If without Else. */
export const ChooseWithOneBranch: Story = {
  name: "Choose with one branch",
  args: { document: chooseWithOneBranch },
  play: async ({ canvasElement }) => {
    await expectLaneFork(canvasElement, "light");
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** A check as the first Step, straight under the start. */
export const CheckAsTheFirstStep: Story = {
  name: "Check as the first Step",
  args: { document: checkFirst },
  play: async ({ canvasElement }) => {
    await expectLaneFork(canvasElement, "dark");
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** A check as the last Step: its lane rejoins just above the end. */
export const CheckAsTheLastStep: Story = {
  name: "Check as the last Step",
  args: { document: checkAsLastStep },
  play: async ({ canvasElement }) => {
    await expectLaneFork(canvasElement, "dark");
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** Under the Only if's stub, two forks drawn in one language. */
export const CheckRightUnderOnlyIf: Story = {
  name: "Check right under Only if",
  args: { document: checkUnderOnlyIf },
  play: async ({ canvasElement }) => {
    await expectLaneFork(canvasElement, "dark");
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** The same at 320px, the narrowest phone the lanes are sized for. */
export const CheckRightUnderOnlyIfSmallPhone: Story = {
  name: "Check right under Only if at 320px",
  args: { document: checkUnderOnlyIf },
  globals: smallPhone,
  play: async ({ canvasElement }) => {
    await expectLaneFork(canvasElement, "dark");
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** An If without Else inside another: two lanes, the outer check's outermost. */
export const IfInsideIf: Story = {
  name: "If inside If",
  args: { document: ifInsideIf },
  play: async ({ canvasElement }) => {
    await expectLaneFork(canvasElement, "door");
    await expectLaneFork(canvasElement, "dark");
    await expect(laneRight(canvasElement, "door/else")).toBeGreaterThan(
      laneRight(canvasElement, "dark/else")
    );
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** The branching basics: the If with Else and the Choose stack; the If without Else keeps its fork. */
export const Branching: Story = {
  name: "Branching",
  args: { document: branchingBasics },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    const rails = [
      ...canvasElement.querySelectorAll('[data-slot="graph-fork-rail"]'),
    ].filter((rail) => getComputedStyle(rail).display !== "none");
    await expect(rails).toHaveLength(2);
    await expectLaneFork(canvasElement, "guests-home");
    await expectNoHorizontalOverflow(canvasElement);
  },
};

// Runs through a lane check.

/** Yes: the path goes down the line through the action; the lane stays quiet. */
export const RunWithoutElseYes: Story = {
  name: "Run · If without Else · Yes",
  args: { document: ifWithoutElse, historyEntry: ifWithoutElseYes },
  play: async ({ canvasElement }) => {
    await expectLaneFork(canvasElement, "dark");
    await pathDrawn(canvasElement);
    await expect(laneTaken(canvasElement, "dark")).toStrictEqual({
      into: true,
      back: true,
      lane: false,
    });
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** No: the path takes the lane around the action, which stays quiet. */
export const RunWithoutElseNo: Story = {
  name: "Run · If without Else · No",
  args: { document: ifWithoutElse, historyEntry: ifWithoutElseNo },
  play: async ({ canvasElement }) => {
    await expectLaneFork(canvasElement, "dark");
    await pathDrawn(canvasElement);
    await expect(laneTaken(canvasElement, "dark")).toStrictEqual({
      into: false,
      back: false,
      lane: true,
    });
    await expect(node(canvasElement, "light-on")).toHaveAttribute(
      "data-state",
      "not-reached"
    );
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** Outer Yes, inner No: the outer line and the inner lane are the path. */
export const RunIfInsideIfInnerNo: Story = {
  name: "Run · If inside If · inner No",
  args: { document: ifInsideIf, historyEntry: ifInsideIfInnerNo },
  play: async ({ canvasElement }) => {
    await expectLaneFork(canvasElement, "door");
    await expectLaneFork(canvasElement, "dark");
    await pathDrawn(canvasElement);
    await expect(laneTaken(canvasElement, "door")).toStrictEqual({
      into: true,
      back: true,
      lane: false,
    });
    await expect(laneTaken(canvasElement, "dark")).toStrictEqual({
      into: false,
      back: false,
      lane: true,
    });
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** Locking failed inside the outer Yes: the path stops there and nothing leads back out. */
export const RunIfInsideIfStoppedInside: Story = {
  name: "Run · If inside If · stopped inside",
  args: { document: ifInsideIf, historyEntry: ifInsideIfStoppedInside },
  play: async ({ canvasElement }) => {
    await expectLaneFork(canvasElement, "door");
    await pathDrawn(canvasElement);
    await expect(laneTaken(canvasElement, "door")).toStrictEqual({
      into: true,
      back: false,
      lane: false,
    });
    await expect(laneTaken(canvasElement, "dark")).toStrictEqual({
      into: false,
      back: false,
      lane: false,
    });
    await expect(node(canvasElement, "tv-off")).toHaveAttribute(
      "data-state",
      "not-reached"
    );
    await expectNoHorizontalOverflow(canvasElement);
  },
};
