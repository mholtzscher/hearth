import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect } from "storybook/test";

import {
  chooseWithDefault,
  chooseWithOneBranch,
  chooseWithThreeBranches,
  chooseWithoutDefault,
} from "../../../../.storybook/automation-basics-fixtures";
import { AutomationGraph } from "./automation-graph";
import {
  graphMeta,
  forkOf,
  sideById,
  sideLabels,
  wordsReady,
} from "./graph-story-helpers";

const meta = {
  title: "Components/Automations/Graph/Basics/Choose",
  component: AutomationGraph,
  tags: ["ai-generated"],
  decorators: graphMeta.decorators,
  args: {
    document: chooseWithOneBranch,
    detail: "every-step",
    headingLevel: 2,
  },
  beforeEach: graphMeta.beforeEach,
  parameters: {
    docs: {
      description: {
        component:
          "A Choose with one branch, with and without Default, and with three branches.",
      },
    },
  },
} satisfies Meta<typeof AutomationGraph>;
export default meta;
type Story = StoryObj<typeof meta>;

/** Choose with one branch and no Default: it reads like an If without Else. */
export const OneBranch: Story = {
  name: "One branch",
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
export const WithDefault: Story = {
  name: "With Default",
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
export const WithoutDefault: Story = {
  name: "Without Default",
  args: { document: chooseWithoutDefault },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    const labels = sideLabels(forkOf(canvasElement, "light"));
    await expect(labels).toHaveLength(3);
    await expect(labels[2]).toBe("Otherwise: carry on");
  },
};

/** Choose with three branches and a Default. */
export const ThreeBranches: Story = {
  name: "Three branches",
  args: { document: chooseWithThreeBranches },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(sideLabels(forkOf(canvasElement, "light"))).toHaveLength(4);
  },
};
