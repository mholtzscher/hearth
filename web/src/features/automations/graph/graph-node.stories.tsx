import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect } from "storybook/test";

import { GraphNode } from "./graph-node";

const meta = {
  title: "Components/GraphNode",
  component: GraphNode,
  tags: ["ai-generated"],
  decorators: [
    (Story) => (
      <div className="p-6">
        <Story />
      </div>
    ),
  ],
  args: {
    kind: "action",
    label: "Command",
    children: 'set Lamp power (Hallway lamp) · parameters {"value":true}',
    nodeId: "lamp-on",
  },
} satisfies Meta<typeof GraphNode>;
export default meta;
type Story = StoryObj<typeof meta>;

/** The start: every Trigger, any of which starts a Run. */
export const Start: Story = {
  args: {
    kind: "start",
    label: "When",
    children: "schedule 30 22 * * * (household timezone) · Trigger nightly",
    nodeId: "#start",
  },
};

/** A check: the If or admission Condition in the read view's wording. */
export const Check: Story = {
  args: {
    kind: "check",
    label: "Check",
    children: "If Illuminance (Porch sensor) is below 10",
    nodeId: "dark",
  },
};

/** A Command or Function Step. */
export const Action: Story = {};

/** A Delay Step. */
export const Wait: Story = {
  args: {
    kind: "wait",
    label: "Delay",
    children: "Wait 10 minutes",
    nodeId: "settle",
  },
};

/** A Notification Step. */
export const Message: Story = {
  args: {
    kind: "message",
    label: "Notification",
    children:
      'Notify Household · title "Goodnight" · message "The house is settled."',
    nodeId: "goodnight",
  },
};

/** A SubAutomation Step: it runs another Automation. */
export const RunsAnotherAutomation: Story = {
  args: {
    kind: "automation",
    label: "Sub automation",
    children: "Run Porch light off",
    nodeId: "porch-routine",
  },
};

/** Set variables and Read State are internal, so they sit quieter. */
export const DataStep: Story = {
  args: {
    kind: "data",
    label: "Read state",
    children:
      "Read State Garage door (Garage door opener) · /position · on unusable: null",
    nodeId: "garage-position",
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByRole("article")).toHaveAttribute(
      "data-kind",
      "data"
    );
  },
};

/** The admission check's stopping side: no Run starts. */
export const Stop: Story = {
  args: {
    kind: "stop",
    label: "Skip",
    children: "No Run starts.",
    nodeId: "#skip",
  },
};

/** The end of the Automation. */
export const End: Story = {
  args: { kind: "end", label: undefined, children: "End", nodeId: "#end" },
};

/** Long text wraps inside the node's width; nothing is cut off. */
export const LongText: Story = {
  args: {
    kind: "message",
    label: "Notification",
    children:
      'Notify Household · title "Windows" · message "The bedroom window is open, rain is expected overnight, and the forecast says the wind will pick up after midnight."',
    nodeId: "windows-rain",
  },
  play: async ({ canvas }) => {
    const node = canvas.getByRole("article");
    await expect(node.scrollWidth).toBeLessThanOrEqual(node.clientWidth);
  },
};

/** In a container narrower than its width, the node shrinks and wraps. */
export const NarrowContainer: Story = {
  decorators: [
    (Story) => (
      <div className="w-[200px]">
        <Story />
      </div>
    ),
  ],
  play: async ({ canvas }) => {
    const node = canvas.getByRole("article");
    await expect(node.getBoundingClientRect().width).toBeLessThanOrEqual(200);
    await expect(node.scrollWidth).toBeLessThanOrEqual(node.clientWidth);
  },
};
