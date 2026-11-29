import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect } from "storybook/test";

import {
  ifInsideIf,
  ifInsideIfInnerNo,
  ifInsideIfOuterNo,
  ifWithElse,
  ifWithElseNo,
  ifWithElseYes,
  ifWithoutElse,
  ifWithoutElseNo,
  ifWithoutElseYes,
} from "../../../../.storybook/automation-basics-fixtures";
import { AutomationGraph } from "./automation-graph";
import { expectTaken, graphMeta } from "./graph-story-helpers";

const meta = {
  title: "Components/Automations/Graph/Basics/Runs through If",
  component: AutomationGraph,
  tags: ["ai-generated"],
  decorators: graphMeta.decorators,
  args: { document: ifWithoutElse, detail: "every-step", headingLevel: 2 },
  beforeEach: graphMeta.beforeEach,
  parameters: {
    docs: {
      description: {
        component:
          "Every way a Run can go through an If, nested Ifs included: only the side it took is the path.",
      },
    },
  },
} satisfies Meta<typeof AutomationGraph>;
export default meta;
type Story = StoryObj<typeof meta>;

export const WithoutElseYes: Story = {
  name: "Without Else · Yes",
  args: { document: ifWithoutElse, historyEntry: ifWithoutElseYes },
  play: async ({ canvasElement }) => {
    await expectTaken(canvasElement, "dark", "dark/then");
  },
};

/** The bypass taken: the line goes straight past the check's Yes side. */
export const WithoutElseNo: Story = {
  name: "Without Else · No",
  args: { document: ifWithoutElse, historyEntry: ifWithoutElseNo },
  play: async ({ canvasElement }) => {
    await expectTaken(canvasElement, "dark", "dark/else");
  },
};

export const WithElseYes: Story = {
  name: "With Else · Yes",
  args: { document: ifWithElse, historyEntry: ifWithElseYes },
  play: async ({ canvasElement }) => {
    await expectTaken(canvasElement, "dark", "dark/then");
  },
};

export const WithElseNo: Story = {
  name: "With Else · No",
  args: { document: ifWithElse, historyEntry: ifWithElseNo },
  play: async ({ canvasElement }) => {
    await expectTaken(canvasElement, "dark", "dark/else");
  },
};

/** Outer Yes, inner No: the path goes into the outer Yes and past the inner check. */
export const InsideIfInnerNo: Story = {
  name: "If inside If · outer Yes, inner No",
  args: { document: ifInsideIf, historyEntry: ifInsideIfInnerNo },
  play: async ({ canvasElement }) => {
    await expectTaken(canvasElement, "door", "door/then");
    await expectTaken(canvasElement, "dark", "dark/else");
  },
};

/** Outer No: the inner check is never reached and stays off the path. */
export const InsideIfOuterNo: Story = {
  name: "If inside If · outer No",
  args: { document: ifInsideIf, historyEntry: ifInsideIfOuterNo },
  play: async ({ canvasElement }) => {
    await expectTaken(canvasElement, "door", "door/else");
    await expect(
      canvasElement.querySelector('[data-node-id="dark"]')
    ).toHaveAttribute("data-state", "not-reached");
  },
};
