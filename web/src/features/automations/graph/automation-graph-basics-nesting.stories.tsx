import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect } from "storybook/test";

import {
  chooseInsideIf,
  deepestNesting,
  ifInsideChoose,
  ifInsideIf,
} from "../../../../.storybook/automation-basics-fixtures";
import { expectNoHorizontalOverflow } from "../../../../.storybook/play";
import { AutomationGraph } from "./automation-graph";
import { graphMeta, forkOf, wordsReady } from "./graph-story-helpers";

const meta = {
  title: "Components/Automations/Graph/Basics/Nesting",
  component: AutomationGraph,
  tags: ["ai-generated"],
  decorators: graphMeta.decorators,
  args: { document: ifInsideIf, detail: "every-step", headingLevel: 2 },
  beforeEach: graphMeta.beforeEach,
  parameters: {
    docs: {
      description: {
        component:
          "Checks inside checks, down to the deepest nesting Core accepts.",
      },
    },
  },
} satisfies Meta<typeof AutomationGraph>;
export default meta;
type Story = StoryObj<typeof meta>;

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
export const Deepest: Story = {
  name: "Deepest",
  args: { document: deepestNesting },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(
      canvasElement.querySelectorAll('[data-slot="graph-fork"]')
    ).toHaveLength(7);
    await expectNoHorizontalOverflow(canvasElement);
  },
};
