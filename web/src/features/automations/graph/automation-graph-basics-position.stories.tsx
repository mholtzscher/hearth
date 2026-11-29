import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect } from "storybook/test";

import {
  checkAsLastStep,
  checkFirst,
  checkThenMoreSteps,
} from "../../../../.storybook/automation-basics-fixtures";
import { AutomationGraph } from "./automation-graph";
import {
  graphMeta,
  forkOf,
  nodes,
  sideLabels,
  wordsReady,
} from "./graph-story-helpers";

const meta = {
  title: "Components/Automations/Graph/Basics/Position",
  component: AutomationGraph,
  tags: ["ai-generated"],
  decorators: graphMeta.decorators,
  args: { document: checkFirst, detail: "every-step", headingLevel: 2 },
  beforeEach: graphMeta.beforeEach,
  parameters: {
    docs: {
      description: {
        component:
          "Where a check sits in the line: first, last, or followed by more Steps.",
      },
    },
  },
} satisfies Meta<typeof AutomationGraph>;
export default meta;
type Story = StoryObj<typeof meta>;

/** A check as the first Step, straight under the start. */
export const FirstStep: Story = {
  name: "First Step",
  args: { document: checkFirst },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(nodes(canvasElement).slice(0, 2)).toStrictEqual([
      "start",
      "check",
    ]);
  },
};

/** A check as the last Step: its sides meet at the end. */
export const LastStep: Story = {
  name: "Last Step",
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
export const FollowedByMoreSteps: Story = {
  name: "Followed by more Steps",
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
