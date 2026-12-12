import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, waitFor, within } from "storybook/test";

import {
  goodnightDocument,
  hallwayDocument,
  porchDocument,
} from "../../../../.storybook/automation-graph-fixtures";
import {
  goodnightCold,
  goodnightGarage,
  goodnightInterrupted,
  goodnightLockFailed,
  goodnightManual,
  hallwayFailed,
  hallwayManual,
  hallwayOlderRevision,
  hallwayRunning,
  hallwaySkipped,
  hallwaySucceeded,
  porchDark,
  porchLight,
} from "../../../../.storybook/automation-run-fixtures";
import { expectNoHorizontalOverflow } from "../../../../.storybook/play";
import { AutomationFlow } from "./automation-flow";
import {
  cardLine,
  findLine,
  flowMeta,
  lineInto,
  node,
  phone,
  placed,
  summary,
} from "./flow-story-helpers";

const meta = {
  title: "Components/Automations/Flow/Runs",
  component: AutomationFlow,
  tags: ["ai-generated"],
  decorators: flowMeta.decorators,
  beforeEach: flowMeta.beforeEach,
  args: {
    document: hallwayDocument,
    variant: "panel",
    headingLevel: 2,
    showHeading: true,
  },
  parameters: {
    ...flowMeta.parameters,
    docs: {
      description: {
        component:
          "Retained Runs and Skips drawn on the definition they ran on: the path taken is orange, and a card adds one line only when the Run did something the plan doesn't say.",
      },
    },
  },
} satisfies Meta<typeof AutomationFlow>;
export default meta;
type Story = StoryObj<typeof meta>;

/** Every Step worked, so no card adds a line; each says "done" to assistive technology. */
export const HallwaySucceeded: Story = {
  name: "Hallway · succeeded",
  args: { historyEntry: hallwaySucceeded },
  play: async ({ canvas, canvasElement }) => {
    await placed(canvasElement);
    await waitFor(() =>
      expect(summary(canvasElement)).toMatch(
        /· Finished\. 4 of 4 steps ran\.$/u
      )
    );
    await expect(cardLine(canvasElement, "lamp-on")).toBeUndefined();
    await expect(
      await canvas.findByRole("article", {
        name: /^Action: Turn on .*, done$/u,
      })
    ).toHaveAttribute("data-state", "done");
    await expect(lineInto(canvasElement, "lamp-on", "settle")).toBe("taken");
  },
};

/** Pressing a reached card shows its Run details in the panel. */
export const HallwayDetails: Story = {
  name: "Hallway · Run details",
  args: { historyEntry: hallwaySucceeded },
  play: async ({ canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "lamp-on"));
    const panel = await canvas.findByRole("region", {
      name: /^Action: Turn on/u,
    });
    await expect(within(panel).getByText("Outcome")).toBeVisible();
    await expect(within(panel).getByText("Configured as")).toBeVisible();
  },
};

/** The lamp was already on: the Only if said no and nothing ran. */
export const HallwaySkipped: Story = {
  name: "Hallway · skipped",
  args: { historyEntry: hallwaySkipped, documentRevision: 3 },
  play: async ({ canvas, canvasElement }) => {
    await findLine(canvasElement, "#admission", "No · was on");
    await expect(node(canvasElement, "lamp-on")).toHaveAttribute(
      "data-state",
      "not-reached"
    );
    await expect(
      canvas.getByRole("article", { name: /Wait 10 minutes, not reached$/u })
    ).toBeVisible();
    await expect(lineInto(canvasElement, "#admission", "#skip")).toBe("taken");
  },
};

/** A Skip from an older revision keeps no Steps; End says so. */
export const HallwayOldSkip: Story = {
  name: "Hallway · skip from an older revision",
  args: { historyEntry: hallwaySkipped, documentRevision: 99 },
  play: async ({ canvasElement }) => {
    await placed(canvasElement);
    await expect(node(canvasElement, "#end")).toHaveTextContent(
      "Steps not shown"
    );
  },
};

/** The first Command failed; nothing after it ran. */
export const HallwayFailed: Story = {
  name: "Hallway · failed",
  args: { historyEntry: hallwayFailed },
  play: async ({ canvas, canvasElement }) => {
    await findLine(
      canvasElement,
      "lamp-on",
      "Failed: the device was unavailable"
    );
    await expect(
      canvas.getByRole("button", { name: "Jump to where it stopped" })
    ).toBeVisible();
    await expect(cardLine(canvasElement, "settle")).toBeUndefined();
    await expect(lineInto(canvasElement, "lamp-on", "settle")).toBe(
      "not-taken"
    );
  },
};

/** Started by hand and still waiting; the line says until when. */
export const HallwayRunning: Story = {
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
      canvas.getByRole("button", { name: "Jump to where it is" })
    ).toBeVisible();
    await expect(
      await canvas.findByRole("article", { name: /^Action: Set .*, not yet$/u })
    ).toHaveAttribute("data-state", "upcoming");
  },
};

export const HallwayStartedByHand: Story = {
  name: "Hallway · started by hand",
  args: { historyEntry: hallwayManual },
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "#start", "Started by hand");
    await findLine(canvasElement, "#admission", "Yes · was off");
  },
};

/** A Run from an older revision draws that revision's snapshot. */
export const HallwayOlderRevision: Story = {
  name: "Hallway · from an older revision",
  args: { historyEntry: hallwayOlderRevision },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText("Wait 5 minutes");
    await expect(
      canvasElement.querySelector('[data-node-id="dim"]')
    ).toBeNull();
  },
};

/** Dark outside: the Yes side ran. */
export const PorchYes: Story = {
  name: "Porch · yes",
  args: { document: porchDocument, historyEntry: porchDark },
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "dark", "Yes · was 4 lx");
    await expect(lineInto(canvasElement, "dark", "porch-on")).toBe("taken");
    await expect(lineInto(canvasElement, "dark", "locked-up")).toBe(
      "not-taken"
    );
  },
};

/** Light outside with the house locked: the No side sent the message. */
export const PorchNo: Story = {
  name: "Porch · no",
  args: { document: porchDocument, historyEntry: porchLight },
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "dark", "No · was 40 lx");
    await expect(node(canvasElement, "motion-alert")).toHaveAttribute(
      "data-state",
      "done"
    );
    await expect(lineInto(canvasElement, "dark", "locked-up")).toBe("taken");
  },
};

export const GoodnightGarageOpen: Story = {
  name: "Goodnight · garage open",
  args: { document: goodnightDocument, historyEntry: goodnightGarage },
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "garage-open", "Yes · was fully open");
    await expect(node(canvasElement, "garage-alert")).toHaveAttribute(
      "data-state",
      "done"
    );
  },
};

export const GoodnightFailedAtLock: Story = {
  name: "Goodnight · failed at the lock",
  args: { document: goodnightDocument, historyEntry: goodnightLockFailed },
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "lock", "Failed: the device was unavailable");
    await expect(node(canvasElement, "goodnight")).toHaveAttribute(
      "data-state",
      "not-reached"
    );
  },
};

export const GoodnightSecondChoice: Story = {
  name: "Goodnight · second choice",
  args: { document: goodnightDocument, historyEntry: goodnightCold },
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "heating", "Matched · was 3 °C");
  },
};

export const GoodnightManualBypass: Story = {
  name: "Goodnight · by hand, Only if bypassed",
  args: { document: goodnightDocument, historyEntry: goodnightManual },
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "#admission", "Not checked: started by hand");
  },
};

export const GoodnightInterrupted: Story = {
  name: "Goodnight · interrupted",
  args: { document: goodnightDocument, historyEntry: goodnightInterrupted },
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByRole("button", { name: "Jump to where it stopped" })
    ).toBeVisible();
  },
};

export const GoodnightOnAPhone: Story = {
  name: "Goodnight · failed, on a phone",
  args: { document: goodnightDocument, historyEntry: goodnightLockFailed },
  globals: phone,
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "lock", "Failed: the device was unavailable");
    await expectNoHorizontalOverflow(canvasElement);
  },
};
