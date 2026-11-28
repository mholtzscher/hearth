import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect } from "storybook/test";

import {
  entityEventTrigger,
  heldStateTrigger,
  noTriggers,
  scheduleTrigger,
  severalTriggers,
  stateChangeTrigger,
  stateTransitionTrigger,
} from "../../../../.storybook/automation-basics-fixtures";
import { AutomationGraph } from "./automation-graph";
import { graphMeta, nodes, startText, wordsReady } from "./graph-story-helpers";

const meta = {
  title: "Components/Automations/Graph/Basics/Starts",
  component: AutomationGraph,
  tags: ["ai-generated"],
  decorators: graphMeta.decorators,
  args: { document: scheduleTrigger, detail: "every-step", headingLevel: 2 },
  beforeEach: graphMeta.beforeEach,
  parameters: {
    docs: {
      description: {
        component:
          "Each kind of Trigger, several Triggers, and none: how the start reads.",
      },
    },
  },
} satisfies Meta<typeof AutomationGraph>;
export default meta;
type Story = StoryObj<typeof meta>;

/** A schedule: the start reads it as a household clock time. */
export const Schedule: Story = {
  name: "Schedule",
  args: { document: scheduleTrigger },
  play: async ({ canvas, canvasElement }) => {
    await expect(
      await canvas.findByText(/^Every day at 6:00\sPM$/u)
    ).toBeVisible();
    await expect(nodes(canvasElement)).toStrictEqual([
      "start",
      "action",
      "end",
    ]);
  },
};

/** An Observation: the Entity's State becomes a value. */
export const StateChange: Story = {
  name: "State change",
  args: { document: stateChangeTrigger },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(startText(canvasElement)).toMatch(/^Motion \(Porch sensor\)/u);
  },
};

/** An Observation that also names the value it changed from. */
export const StateChangeFromAValue: Story = {
  name: "State change from a value",
  args: { document: stateTransitionTrigger },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(startText(canvasElement)).toMatch(
      /^Contact \(Bedroom window\)/u
    );
  },
};

/** An Entity Event, such as a button press. */
export const DeviceEvent: Story = {
  name: "Device event",
  args: { document: entityEventTrigger },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(startText(canvasElement)).toMatch(/single press/u);
  },
};

/** A held State: the value stays for a while before the Run starts. */
export const HeldState: Story = {
  name: "Held State",
  args: { document: heldStateTrigger },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    await expect(startText(canvasElement)).toMatch(/5 minutes/u);
  },
};

/** Several Triggers: any one starts a Run; the start lists them joined by "Or". */
export const SeveralTriggers: Story = {
  name: "Several Triggers",
  args: { document: severalTriggers },
  play: async ({ canvasElement }) => {
    await wordsReady(canvasElement);
    const items = canvasElement.querySelectorAll('[data-node-id="#start"] li');
    await expect(items).toHaveLength(3);
    await expect(items[1]).toHaveTextContent(/^Or /u);
    await expect(items[2]).toHaveTextContent(/^Or /u);
  },
};

/** No Triggers: it runs only when someone starts it or another Automation runs it. */
export const NoTriggers: Story = {
  name: "No Triggers",
  args: { document: noTriggers },
  play: async ({ canvas }) => {
    await expect(
      canvas.getByText(
        "Only when someone starts it, or another Automation runs it"
      )
    ).toBeVisible();
  },
};
