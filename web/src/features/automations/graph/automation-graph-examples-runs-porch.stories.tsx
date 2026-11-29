import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect } from "storybook/test";

import {
  hallwayDocument,
  porchDocument,
} from "../../../../.storybook/automation-graph-fixtures";
import {
  porchDark,
  porchLight,
} from "../../../../.storybook/automation-run-fixtures";
import { AutomationGraph } from "./automation-graph";
import { graphMeta, findLine, node } from "./graph-story-helpers";

const meta = {
  title: "Components/Automations/Graph/Examples/Runs/Porch",
  component: AutomationGraph,
  tags: ["ai-generated"],
  decorators: graphMeta.decorators,
  args: { document: hallwayDocument, headingLevel: 2 },
  beforeEach: graphMeta.beforeEach,
  parameters: {
    docs: {
      description: {
        component: "Porch's retained Runs: one down each side of its check.",
      },
    },
  },
} satisfies Meta<typeof AutomationGraph>;
export default meta;
type Story = StoryObj<typeof meta>;

/** Dark outside: the Yes side ran. */
export const Yes: Story = {
  name: "Yes",
  args: { document: porchDocument, historyEntry: porchDark },
  play: async ({ canvas, canvasElement }) => {
    await findLine(canvasElement, "dark", "Yes · was 4 lx");
    await expect(
      canvasElement.querySelector('[data-side-id="dark/then"]')
    ).toHaveAttribute("data-taken", "taken");
    await expect(canvas.getByText("Taken:")).toBeInTheDocument();
  },
};

/** Light outside with the house locked: the No side sent the message. */
export const No: Story = {
  name: "No",
  args: { document: porchDocument, historyEntry: porchLight },
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "dark", "No · was 40 lx");
    await expect(
      canvasElement.querySelector('[data-side-id="dark/else"]')
    ).toHaveAttribute("data-taken", "taken");
    await expect(node(canvasElement, "motion-alert")).toHaveAttribute(
      "data-state",
      "done"
    );
    // The line leaves this fork inside the wider No side's track, so that
    // side's bar is shared: only the stretch toward No is the path.
    const bars = ["dark/then", "dark/else"].map(
      (side) =>
        getComputedStyle(
          canvasElement.querySelector(
            `[data-side-id="${side}"] > [data-slot="graph-fork-split"]`
          ) ?? canvasElement
        ).borderTopColor
    );
    await expect(bars[1]).toBe(bars[0]);
  },
};
