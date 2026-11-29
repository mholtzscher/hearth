import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, waitFor } from "storybook/test";

import { hallwayDocument } from "../../../../.storybook/automation-graph-fixtures";
import {
  hallwayFailed,
  hallwayManual,
  hallwayOlderRevision,
  hallwayRunning,
  hallwaySkipped,
  hallwaySucceeded,
} from "../../../../.storybook/automation-run-fixtures";
import { expectNoHorizontalOverflow } from "../../../../.storybook/play";
import { AutomationGraph } from "./automation-graph";
import {
  graphMeta,
  cardLine,
  findLine,
  node,
  phone,
  summary,
} from "./graph-story-helpers";

const meta = {
  title: "Components/Automations/Graph/Examples/Runs/Hallway",
  component: AutomationGraph,
  tags: ["ai-generated"],
  decorators: graphMeta.decorators,
  args: { document: hallwayDocument, headingLevel: 2 },
  beforeEach: graphMeta.beforeEach,
  parameters: {
    docs: {
      description: {
        component: "Hallway's retained Runs, each drawn on its own snapshot.",
      },
    },
  },
} satisfies Meta<typeof AutomationGraph>;
export default meta;
type Story = StoryObj<typeof meta>;

/** Last evening's Run: every Step worked, so no card adds anything. */
export const Succeeded: Story = {
  name: "Succeeded",
  args: { historyEntry: hallwaySucceeded },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByRole("link", { name: "Lamp brightness (Hallway lamp)" });
    await waitFor(() =>
      expect(summary(canvasElement)).toMatch(
        /^Nov \d+, \d+:30\s[AP]M · Finished\. 4 of 4 steps ran\.$/u
      )
    );
    await expect(cardLine(canvasElement, "lamp-on")).toBeUndefined();
    await expect(cardLine(canvasElement, "#start")).toBeUndefined();
    await expect(
      canvas.getByRole("article", { name: /Turn on .*\s?, done$/u })
    ).toHaveAttribute("data-state", "done");
  },
};

export const SucceededPhone: Story = {
  name: "Succeeded on a phone",
  args: { historyEntry: hallwaySucceeded },
  globals: phone,
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByRole("link", { name: "Lamp brightness (Hallway lamp)" });
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** The lamp was already on: the admission check said no and nothing ran. */
export const Skipped: Story = {
  name: "Skipped",
  args: { historyEntry: hallwaySkipped, documentRevision: 3 },
  play: async ({ canvas, canvasElement }) => {
    await findLine(canvasElement, "#admission", "No · was on");
    await waitFor(() =>
      expect(summary(canvasElement)).toMatch(
        /· Didn't run: the Only if check said no\.$/u
      )
    );
    await expect(cardLine(canvasElement, "#start")).toBeUndefined();
    await expect(node(canvasElement, "lamp-on")).toHaveAttribute(
      "data-state",
      "not-reached"
    );
    await expect(
      canvas.getByRole("article", { name: /Wait 10 minutes\s?, not reached$/u })
    ).toBeVisible();
  },
};

/** The first Command failed: the lamp was unavailable. */
export const FailedAtFirstCommand: Story = {
  name: "Failed at the first Command",
  args: { historyEntry: hallwayFailed },
  play: async ({ canvas, canvasElement }) => {
    await findLine(
      canvasElement,
      "lamp-on",
      "Failed: the device was unavailable"
    );
    await waitFor(() =>
      expect(summary(canvasElement)).toMatch(
        /· Failed at “Turn on Lamp power \(Hallway lamp\)”\. 1 of 4 steps ran\.$/u
      )
    );
    await expect(
      canvas.getByRole("article", { name: /Turn on .*Failed: the device/u })
    ).toBeVisible();
    await expect(cardLine(canvasElement, "settle")).toBeUndefined();
    await expect(
      canvas.queryByRole("button", { name: "Details: Wait 10 minutes" })
    ).not.toBeInTheDocument();
  },
};

/** Started by hand a few minutes ago and still inside its wait; the dot breathes. */
export const MotionRunInProgress: Story = {
  name: "Motion · Run in progress",
  tags: ["motion"],
  args: { historyEntry: hallwayRunning },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText(/^Waiting until \d/u);
    await expect(node(canvasElement, "settle")).toHaveAttribute(
      "data-state",
      "running"
    );
    await expect(
      node(canvasElement, "settle").querySelector(
        '[data-slot="pending-command-dot"]'
      )
    ).not.toBeNull();
    await expect(
      await canvas.findByRole("article", { name: /^Action Set .*, not yet$/u })
    ).toHaveAttribute("data-state", "upcoming");
  },
};

/** Started by hand yesterday morning; the Trigger did not start it, so the start says so. */
export const StartedByHand: Story = {
  name: "Started by hand",
  args: { historyEntry: hallwayManual },
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "#start", "Started by hand");
    await findLine(canvasElement, "#admission", "Yes · was off");
    await waitFor(() =>
      expect(summary(canvasElement)).toMatch(
        /^Nov \d+, \d+:15\s[AP]M · Finished/u
      )
    );
  },
};

/** A Run from an older revision draws that revision's snapshot: a 5-minute wait and no dimming. */
export const FromOlderRevision: Story = {
  name: "From an older revision",
  args: { historyEntry: hallwayOlderRevision },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText("Wait 5 minutes");
    await expect(
      canvasElement.querySelector('[data-node-id="dim"]')
    ).toBeNull();
    await waitFor(() =>
      expect(summary(canvasElement)).toMatch(
        /· Finished\. 3 of 3 steps ran\.$/u
      )
    );
  },
};
