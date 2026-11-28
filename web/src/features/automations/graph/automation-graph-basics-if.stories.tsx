import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect } from "storybook/test";

import {
  ifOnExpression,
  ifOnGroup,
  ifOnTrigger,
  ifWithElse,
  ifWithoutElse,
} from "../../../../.storybook/automation-basics-fixtures";
import { AutomationGraph } from "./automation-graph";
import {
  graphMeta,
  forkOf,
  sideById,
  sideLabels,
  sidesOf,
  wordsReady,
} from "./graph-story-helpers";

const meta = {
  title: "Components/Automations/Graph/Basics/If",
  component: AutomationGraph,
  tags: ["ai-generated"],
  decorators: graphMeta.decorators,
  args: { document: ifWithoutElse, detail: "every-step", headingLevel: 2 },
  beforeEach: graphMeta.beforeEach,
  parameters: {
    docs: {
      description: {
        component:
          "An If with and without Else, and on each kind of Condition.",
      },
    },
  },
} satisfies Meta<typeof AutomationGraph>;
export default meta;
type Story = StoryObj<typeof meta>;

/** If without Else: Yes has a Step; No is a bypass that carries on. */
export const WithoutElse: Story = {
  name: "Without Else",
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
export const WithElse: Story = {
  name: "With Else",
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
export const OnAGroup: Story = {
  name: "On a group",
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
export const OnWhichTrigger: Story = {
  name: "On which Trigger started it",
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
export const OnAnExpression: Story = {
  name: "On an expression",
  args: { document: ifOnExpression },
  play: async ({ canvas, canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(canvas.getByText("vars.late")).toBeVisible();
  },
};
