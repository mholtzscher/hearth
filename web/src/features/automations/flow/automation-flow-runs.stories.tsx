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
  skipWith,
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

/** A completed Run distinguishes matching State reports from accepted messages. */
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
    await findLine(canvasElement, "lamp-on", "Matching state reported");
    await waitFor(() =>
      expect(cardLine(canvasElement, "settle")).toMatch(
        /^Wait ended at (?:5|17):40:04/u
      )
    );
    await findLine(
      canvasElement,
      "tell",
      "Message accepted · delivery unknown"
    );
    await expect(
      await canvas.findByRole("article", {
        name: "Action: Lamp power, Turn on, Matching state reported",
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
      name: /Lamp power/u,
    });
    const details = within(panel);
    await expect(details.getByText("Matching state reported")).toBeVisible();
    await expect(details.getByText("2 s")).toBeVisible();
    const toggle = details.getByRole("button", { name: "Technical details" });
    await expect(toggle).toHaveAttribute("aria-expanded", "false");
    await userEvent.click(toggle);
    await expect(await details.findByText(/parameters/u)).toBeVisible();
  },
};

const expectAdmissionColor = async (root: HTMLElement, token: string) => {
  const color = getComputedStyle(root).getPropertyValue(token).trim();
  const line = node(root, "#admission").querySelector(
    '[data-slot="flow-run-line"]'
  );
  await expect(line).toHaveStyle({ color });
};

/** The lamp was already on: the Only if said no and nothing ran. */
export const HallwaySkipped: Story = {
  name: "Hallway · skipped",
  args: { historyEntry: hallwaySkipped, documentRevision: 3 },
  play: async ({ canvas, canvasElement }) => {
    await findLine(canvasElement, "#admission", "No · was on");
    await expectAdmissionColor(canvasElement, "--muted-foreground");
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

const goodnightUnknown = skipWith("conditions_unknown");

/** Missing State left the Only if check unanswered. */
export const GoodnightUnknown: Story = {
  name: "Goodnight · Only if unknown",
  args: {
    document: goodnightDocument,
    documentRevision: 3,
    historyEntry: goodnightUnknown,
  },
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "#admission", "Couldn't tell");
    await expectAdmissionColor(canvasElement, "--warning");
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
      canvas.queryByRole("button", { name: /^Jump to where it /u })
    ).toBeNull();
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
    const jump = canvas.getByRole("button", { name: "Jump to where it is" });
    await expect(jump).toBeVisible();
    await expect(
      await canvas.findByRole("article", {
        name: "Action: Lamp brightness, Set brightness to 40 %, not yet",
      })
    ).toHaveAttribute("data-state", "upcoming");
    await userEvent.click(jump);
    await expect(await canvas.findByText("4 min 26 s elapsed")).toBeVisible();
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
        name: /^Wait: 5 minutes, Wait ended at (?:1|13):35:04/u,
      })
    ).toBeVisible();
    await expect(
      canvasElement.querySelector('[data-node-id="dim"]')
    ).toBeNull();
    await userEvent.click(node(canvasElement, "settle"));
    const panel = await canvas.findByRole("region", { name: /Wait/u });
    await expect(
      within(panel).getByText(/^Wait ended at (?:1|13):35:04/u)
    ).toBeVisible();
    await expect(panel).toHaveTextContent(/Started .*(?:1|13):30:04/u);
    await expect(panel).not.toHaveTextContent(/Elapsed|Waited/u);
  },
};

const edgeZIndex = (root: HTMLElement, source: string, target: string) => {
  const svg = root.querySelector(
    `svg:has([data-id="${CSS.escape(`${source}->${target}`)}"])`
  );
  if (!svg) {
    throw new Error(`Missing edge from ${source} to ${target}`);
  }
  return Number(getComputedStyle(svg).zIndex);
};

/** Dark outside: the Yes side ran. */
export const PorchYes: Story = {
  name: "Porch · dark outside, light turns on",
  args: { document: porchDocument, historyEntry: porchDark },
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "dark", "Yes · was 4 lx");
    await expect(lineInto(canvasElement, "dark", "porch-on")).toBe("taken");
    await expect(lineInto(canvasElement, "dark", "locked-up")).toBe(
      "not-taken"
    );
    const expectYesAboveNo = () =>
      expect(edgeZIndex(canvasElement, "dark", "porch-on")).toBeGreaterThan(
        edgeZIndex(canvasElement, "dark", "locked-up")
      );
    await expectYesAboveNo();
    await userEvent.click(node(canvasElement, "locked-up"));
    await waitFor(() => {
      const selected = canvasElement.querySelector('[data-id="locked-up"]');
      expect(
        selected && Number(getComputedStyle(selected).zIndex)
      ).toBeGreaterThan(0);
    });
    await expectYesAboveNo();
  },
};

/** Light outside with the house locked: the No side sent the message. */
export const PorchNo: Story = {
  name: "Porch · daylight, locked door sends notification",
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
  name: "Goodnight · cold weather selects heating range",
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
    await expect(
      edgeZIndex(canvasElement, nightly, "#start/join")
    ).toBeGreaterThan(edgeZIndex(canvasElement, bedside, "#start/join"));
    await userEvent.click(node(canvasElement, "heating"));
    const panel = await within(canvasElement).findByRole("region", {
      name: /Choose/u,
    });
    await waitFor(() =>
      expect(panel).toHaveTextContent(/below 8 °C.*was 3 °C/u)
    );
    await expect(panel).not.toHaveTextContent("8000");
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
  play: async ({ canvas, canvasElement }) => {
    await waitFor(() =>
      expect(node(canvasElement, "settle")).toHaveAttribute(
        "data-state",
        "interrupted"
      )
    );
    await expect(summary(canvasElement)).toContain("Hearth restarted");
    await expect(
      canvas.queryByRole("button", { name: /^Jump to where it /u })
    ).toBeNull();
  },
};

export const GoodnightOnAPhone: Story = {
  name: "Goodnight · failed, on a phone",
  args: { document: goodnightDocument, historyEntry: goodnightLockFailed },
  globals: phone,
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "lock", "Failed: the device was unavailable");
    await userEvent.click(node(canvasElement, "lock"));
    const sheet = await within(canvasElement.ownerDocument.body).findByRole(
      "dialog"
    );
    const details = within(sheet);
    await expect(
      details.getByText("Failed: the device was unavailable")
    ).toBeVisible();
    const toggle = details.getByRole("button", { name: "Technical details" });
    await expect(toggle.getBoundingClientRect().height).toBeGreaterThanOrEqual(
      44
    );
    await userEvent.click(toggle);
    await expect(await details.findByText(/entity_unavailable/u)).toBeVisible();
    await expect(sheet.scrollWidth).toBeLessThanOrEqual(sheet.clientWidth);
    await expectNoHorizontalOverflow(canvasElement);
  },
};
