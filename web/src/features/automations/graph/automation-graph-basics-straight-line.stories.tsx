import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect } from "storybook/test";

import {
  everyStepKind,
  runAnother,
  stepsInSequence,
  waitBetweenSteps,
} from "../../../../.storybook/automation-basics-fixtures";
import { AutomationGraph } from "./automation-graph";
import { graphMeta, nodes, wordsReady } from "./graph-story-helpers";

const meta = {
  title: "Components/Automations/Graph/Basics/Straight line",
  component: AutomationGraph,
  tags: ["ai-generated"],
  decorators: graphMeta.decorators,
  args: { document: stepsInSequence, detail: "every-step", headingLevel: 2 },
  beforeEach: graphMeta.beforeEach,
  parameters: {
    docs: {
      description: {
        component:
          "Steps one after another, with no check: a sequence, a Wait, each kind of Step, and another Automation.",
      },
    },
  },
} satisfies Meta<typeof AutomationGraph>;
export default meta;
type Story = StoryObj<typeof meta>;

/** Three plain actions, one after another. */
export const Sequence: Story = {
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
export const Wait: Story = {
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
