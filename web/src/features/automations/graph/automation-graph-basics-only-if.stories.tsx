import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect } from "storybook/test";

import {
  checkUnderOnlyIf,
  onlyIf,
  onlyIfGroup,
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
  title: "Components/Automations/Graph/Basics/Only if",
  component: AutomationGraph,
  tags: ["ai-generated"],
  decorators: graphMeta.decorators,
  args: { document: onlyIf, detail: "every-step", headingLevel: 2 },
  beforeEach: graphMeta.beforeEach,
  parameters: {
    docs: {
      description: {
        component:
          "The admission check before anything runs: one check, a group, and a check right under it.",
      },
    },
  },
} satisfies Meta<typeof AutomationGraph>;
export default meta;
type Story = StoryObj<typeof meta>;

/** One State check before anything runs; "No" ends in a short stub. */
export const OneCheck: Story = {
  name: "One check",
  args: { document: onlyIf },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(sideLabels(forkOf(canvasElement, "#admission"))).toStrictEqual(
      ["Yes", "No: nothing happens"]
    );
  },
};

/** An Only if made of all of, any of and not, with one group inside another. */
export const AGroup: Story = {
  name: "A group",
  args: { document: onlyIfGroup },
  play: async ({ canvas, canvasElement }) => {
    await wordsReady(canvasElement);
    const check = forkOf(canvasElement, "#admission").querySelector(
      '[data-slot="graph-node-text"]'
    );
    // All of these, a nested any as "or" in brackets, and a not.
    await expect(check).toHaveTextContent(/^All of these: /u);
    await expect(check).toHaveTextContent(/ or Guest mode/u);
    await expect(check).toHaveTextContent(/is not on/u);
    await expect(canvas.getByText(/All of these/u)).toBeVisible();
  },
};

/** A check straight under the Only if's stub. */
export const CheckRightUnder: Story = {
  name: "A check right under it",
  args: { document: checkUnderOnlyIf },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(nodes(canvasElement).slice(0, 3)).toStrictEqual([
      "start",
      "check",
      "check",
    ]);
  },
};
