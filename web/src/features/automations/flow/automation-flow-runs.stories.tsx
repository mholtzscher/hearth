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
          "Retained Runs and Skips drawn on the definition they ran on: the path taken is orange, and reached cards show evidence from the Run.",
      },
    },
  },
} satisfies Meta<typeof AutomationFlow>;
export default meta;
type Story = StoryObj<typeof meta>;

/** A completed Run distinguishes confirmed Commands from accepted messages. */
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
    await findLine(
      canvasElement,
      "lamp-on",
      "Command confirmed by device report"
    );
    await findLine(canvasElement, "settle", "Waited 10 minutes");
    await findLine(
      canvasElement,
      "tell",
      "Message accepted · delivery unknown"
    );
    await expect(
      await canvas.findByRole("article", {
        name: "Action: Lamp power, Turn on, Command confirmed by device report",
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
      canvas.getByRole("article", { name: "Wait: 10 minutes, not reached" })
    ).toBeVisible();
    await expect(lineInto(canvasElement, "#admission", "#skip")).toBe("taken");
  },
};

/** A Skip from an older revision explains why its Steps are missing. */
export const HallwayOldSkip: Story = {
  name: "Hallway · skip from an older revision",
  args: { historyEntry: hallwaySkipped, documentRevision: 99 },
  play: async ({ canvasElement }) => {
    await placed(canvasElement);
    await expect(node(canvasElement, "#end")).toHaveTextContent("No steps ran");
    await expect(node(canvasElement, "#end")).toHaveTextContent(
      "History saved only the triggers and the Only if check for this version."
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
      await canvas.findByRole("article", {
        name: "Action: Lamp brightness, Set brightness to 40 %, not yet",
      })
    ).toHaveAttribute("data-state", "upcoming");
  },
};

export const HallwayStartedByHand: Story = {
  name: "Hallway · started by hand",
  args: { historyEntry: hallwayManual },
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "#admission", "Yes · was off");
    await expect(summary(canvasElement)).toMatch(/^Started by hand · /u);
    await expect(cardLine(canvasElement, "#start")).toBeUndefined();
    await expect(node(canvasElement, "#start")).toHaveAttribute(
      "data-state",
      "not-reached"
    );
    await waitFor(() =>
      expect(lineInto(canvasElement, "#start", "#admission")).toBe("not-taken")
    );
  },
};

/** A Run from an older revision draws that revision's snapshot. */
export const HallwayOlderRevision: Story = {
  name: "Hallway · from an older revision",
  args: { historyEntry: hallwayOlderRevision },
  play: async ({ canvas, canvasElement }) => {
    await expect(
      await canvas.findByRole("article", {
        name: "Wait: 5 minutes, Waited 5 minutes",
      })
    ).toBeVisible();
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
    const nightly = "#start/trigger/nightly";
    const bedside = "#start/trigger/bedside";
    await findLine(canvasElement, nightly, "Matched");
    await expect(node(canvasElement, bedside)).toHaveAttribute(
      "data-state",
      "not-reached"
    );
    await waitFor(() => {
      expect(lineInto(canvasElement, nightly, "#start/join")).toBe("taken");
      expect(lineInto(canvasElement, bedside, "#start/join")).toBe("not-taken");
      expect(lineInto(canvasElement, "heating", "heat-high")).toBe("not-taken");
      expect(lineInto(canvasElement, "heating", "heat-mid")).toBe("taken");
      expect(lineInto(canvasElement, "heating", "heat-low")).toBe("not-taken");
    });
  },
};

export const GoodnightManualBypass: Story = {
  name: "Goodnight · by hand, Only if bypassed",
  args: { document: goodnightDocument, historyEntry: goodnightManual },
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "#admission", "Not checked: started by hand");
    await expect(summary(canvasElement)).toMatch(/^Started by hand · /u);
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
