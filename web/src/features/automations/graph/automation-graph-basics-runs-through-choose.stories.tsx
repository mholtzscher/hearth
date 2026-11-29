import type { Meta, StoryObj } from "@storybook/react-vite";

import {
  chooseDefault,
  chooseFirstBranch,
  chooseLaterBranch,
  chooseNothingMatched,
  chooseWithThreeBranches,
  chooseWithoutDefault,
} from "../../../../.storybook/automation-basics-fixtures";
import { AutomationGraph } from "./automation-graph";
import { graphMeta, expectTaken } from "./graph-story-helpers";

const meta = {
  title: "Components/Automations/Graph/Basics/Runs through Choose",
  component: AutomationGraph,
  tags: ["ai-generated"],
  decorators: graphMeta.decorators,
  args: {
    document: chooseWithThreeBranches,
    detail: "every-step",
    headingLevel: 2,
  },
  beforeEach: graphMeta.beforeEach,
  parameters: {
    docs: {
      description: {
        component:
          "Every way a Run can go through a Choose: only the side it took is the path.",
      },
    },
  },
} satisfies Meta<typeof AutomationGraph>;
export default meta;
type Story = StoryObj<typeof meta>;

export const FirstBranch: Story = {
  name: "First branch",
  args: { document: chooseWithThreeBranches, historyEntry: chooseFirstBranch },
  play: async ({ canvasElement }) => {
    await expectTaken(canvasElement, "light", "light/branch/very-dark");
  },
};

export const LaterBranch: Story = {
  name: "A later branch",
  args: { document: chooseWithThreeBranches, historyEntry: chooseLaterBranch },
  play: async ({ canvasElement }) => {
    await expectTaken(canvasElement, "light", "light/branch/dusk");
  },
};

export const TookOtherwise: Story = {
  name: "Took Otherwise",
  args: { document: chooseWithThreeBranches, historyEntry: chooseDefault },
  play: async ({ canvasElement }) => {
    await expectTaken(canvasElement, "light", "light/default");
  },
};

/** Nothing matched and there is no Default: the bypass is the path. */
export const NothingMatched: Story = {
  name: "Nothing matched",
  args: { document: chooseWithoutDefault, historyEntry: chooseNothingMatched },
  play: async ({ canvasElement }) => {
    await expectTaken(canvasElement, "light", "light/default");
  },
};
