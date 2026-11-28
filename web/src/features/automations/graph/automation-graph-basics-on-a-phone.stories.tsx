import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect } from "storybook/test";

import { branchingBasics } from "../../../../.storybook/automation-basics-fixtures";
import { expectNoHorizontalOverflow } from "../../../../.storybook/play";
import { AutomationGraph } from "./automation-graph";
import { graphMeta, phone, wordsReady } from "./graph-story-helpers";

const meta = {
  title: "Components/Automations/Graph/Basics/On a phone",
  component: AutomationGraph,
  tags: ["ai-generated"],
  decorators: graphMeta.decorators,
  args: { document: branchingBasics, detail: "every-step", headingLevel: 2 },
  beforeEach: graphMeta.beforeEach,
  parameters: {
    docs: {
      description: {
        component: "The branching basics at phone width.",
      },
    },
  },
} satisfies Meta<typeof AutomationGraph>;
export default meta;
type Story = StoryObj<typeof meta>;

/** The branching basics stacked at phone width: each fork's sides fall under one rail. */
export const Branching: Story = {
  name: "Branching",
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
