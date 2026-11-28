import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, waitFor } from "storybook/test";

import {
  automationGraphHandlers,
  fallbackDocument,
  goodnightDocument,
  hallwayDocument,
  manualDocument,
  porchDocument,
  porchOffAutomationId,
} from "../../../../.storybook/automation-graph-fixtures";
import {
  goodnightBedside,
  goodnightClean,
  goodnightCold,
  goodnightGarage,
  goodnightInterrupted,
  goodnightLockFailed,
  goodnightManual,
  hallwayFailed,
  hallwayOlderRevision,
  hallwayRunning,
  hallwaySkipped,
  hallwaySucceeded,
  porchDark,
  porchLight,
} from "../../../../.storybook/automation-run-fixtures";
import { expectNoHorizontalOverflow } from "../../../../.storybook/play";
import { AutomationGraph } from "./automation-graph";

const phone = { viewport: { value: "phone", isRotated: false } };

const meta = {
  title: "Components/AutomationGraph",
  component: AutomationGraph,
  tags: ["ai-generated"],
  decorators: [
    (Story) => (
      <div className="max-tablet:px-5 px-7 py-6">
        <Story />
      </div>
    ),
  ],
  args: { document: hallwayDocument, headingLevel: 2 },
  beforeEach: ({ msw }) => {
    msw.use(...automationGraphHandlers());
  },
} satisfies Meta<typeof AutomationGraph>;
export default meta;
type Story = StoryObj<typeof meta>;

/** A schedule, an admission check, then a straight line of Steps, in household words. */
export const Hallway: Story = {
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByRole("region", { name: "Hallway light at dusk" })
    ).toBeVisible();
    await expect(await canvas.findByText(/Tell Household/u)).toBeVisible();
    await expect(canvas.getByText("Every day at 5:30 PM")).toBeVisible();
    await expect(
      canvas.getByRole("link", { name: "Lamp brightness (Hallway lamp)" })
    ).toBeVisible();
    await expect(canvas.getByText("No: nothing happens")).toBeVisible();
  },
};

export const HallwayPhone: Story = {
  globals: phone,
  play: async ({ canvas, canvasElement }) => {
    await expect(await canvas.findByText(/Tell Household/u)).toBeVisible();
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** An Observation Trigger and an If with a nested If on its No side. */
export const Porch: Story = {
  args: { document: porchDocument },
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByRole("link", { name: "Motion (Porch sensor)" })
    ).toBeVisible();
    await expect(await canvas.findByText(/is below 10\slx/u)).toBeVisible();
    await expect(canvas.getByRole("list", { name: "No" })).toBeVisible();
    await expect(canvas.getByText("No: carry on")).toBeVisible();
  },
};

export const PorchPhone: Story = {
  args: { document: porchDocument },
  globals: phone,
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText(/is below 10\slx/u);
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** Two Triggers, an admission check, nine checks nested three deep, and every node kind. */
export const Goodnight: Story = {
  args: { document: goodnightDocument },
  play: async ({ canvas, canvasElement }) => {
    await expect(
      await canvas.findByRole("link", { name: "Porch light off" })
    ).toHaveAttribute("href", `/automations/${porchOffAutomationId}`);
    await expect(
      await canvas.findByText(/to heat at 19\s°C and cool at 24\s°C/u)
    ).toBeVisible();
    await expect(
      canvasElement.querySelectorAll('[data-slot="graph-fork"]')
    ).toHaveLength(10);
    await expect(
      new Set(
        [
          ...canvasElement.querySelectorAll<HTMLElement>(
            '[data-slot="graph-node"]'
          ),
        ].map((node) => node.dataset.kind)
      )
    ).toStrictEqual(
      new Set([
        "start",
        "check",
        "action",
        "wait",
        "message",
        "automation",
        "data",
        "end",
      ])
    );
  },
};

export const GoodnightPhone: Story = {
  args: { document: goodnightDocument },
  globals: phone,
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText(/to heat at 19\s°C and cool at 24\s°C/u);
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** The same routine exactly as configured, as a page will offer it. */
export const GoodnightExactWording: Story = {
  args: { document: goodnightDocument, wording: "exact" },
  play: async ({ canvas }) => {
    await canvas.findAllByRole("link", {
      name: "Front door (Front door lock)",
    });
    await expect(
      canvas.getByText(/schedule 30 22 \* \* \* \(household timezone\)/u)
    ).toBeVisible();
    await expect(canvas.getAllByText("Then · true").length).toBeGreaterThan(1);
  },
};

/** Parts with no household form keep their exact wording inside plain mode. */
export const PlainWithFallback: Story = {
  args: { document: fallbackDocument },
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByRole("link", { name: "Lamp power (Hallway lamp)" })
    ).toBeVisible();
    await expect(canvas.getByText("Turn on", { exact: false })).toBeVisible();
    await expect(canvas.getByText("vars.reading")).toBeVisible();
    await expect(
      canvas.getByRole("link", { name: "Lamp color (Hallway lamp)" })
    ).toBeVisible();
    await expect(canvas.getByText(/position_seconds/u)).toBeVisible();
    await expect(canvas.getByText(/Reading mode/u)).toBeVisible();
  },
};

/** No Triggers and no Conditions: the start says how it can run. */
export const ManualOnly: Story = {
  args: { document: manualDocument },
  play: async ({ canvas }) => {
    await expect(
      canvas.getByText(
        "Only when someone starts it, or another Automation runs it"
      )
    ).toBeVisible();
    await canvas.findByText(/Turn on/u);
    await expect(canvas.queryByText("Only if")).not.toBeInTheDocument();
  },
};

// Runs: the path a retained Run took, drawn on its own snapshot.

const summary = (canvasElement: HTMLElement) =>
  canvasElement.querySelector('[data-slot="automation-graph-summary"]')
    ?.textContent;
/** Waits for an evidence line that reads `text`, links included. */
const findEvidence = (canvasElement: HTMLElement, text: RegExp) =>
  waitFor(() => {
    const found = [
      ...canvasElement.querySelectorAll('[data-slot="graph-node-evidence"]'),
    ].find((element) => text.test(element.textContent ?? ""));
    if (!found) {
      throw new Error(`No evidence matching ${text}`);
    }
    return found;
  });
const node = (canvasElement: HTMLElement, id: string) => {
  const found = canvasElement.querySelector<HTMLElement>(
    `[data-slot="graph-node"][data-node-id="${id}"]`
  );
  if (!found) {
    throw new Error(`No node ${id}`);
  }
  return found;
};

/** Last evening's Run: every Step done, the path orange to the end. */
export const RunHallwaySucceeded: Story = {
  args: { historyEntry: hallwaySucceeded },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByRole("link", { name: "Lamp brightness (Hallway lamp)" });
    await expect(summary(canvasElement)).toBe("Finished. 4 of 4 steps ran.");
    await expect(node(canvasElement, "dim")).toHaveAttribute(
      "data-state",
      "done"
    );
    await expect(
      canvas.getByRole("article", { name: /Turn on .*Done/u })
    ).toBeVisible();
  },
};

export const RunHallwaySucceededPhone: Story = {
  args: { historyEntry: hallwaySucceeded },
  globals: phone,
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByRole("link", { name: "Lamp brightness (Hallway lamp)" });
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** The lamp was already on: the admission check said no and nothing ran. */
export const RunHallwaySkipped: Story = {
  args: { historyEntry: hallwaySkipped, documentRevision: 3 },
  play: async ({ canvasElement }) => {
    await findEvidence(canvasElement, /Lamp power \(Hallway lamp\) was on/u);
    await expect(summary(canvasElement)).toBe(
      "Didn't run: the Only if check said no."
    );
    await expect(node(canvasElement, "#admission")).toHaveAttribute(
      "data-state",
      "skipped"
    );
    await expect(node(canvasElement, "lamp-on")).toHaveAttribute(
      "data-state",
      "not-reached"
    );
  },
};

/** The first Command failed: the lamp was unavailable, so nothing confirmed it. */
export const RunHallwayFailedAtFirstCommand: Story = {
  args: { historyEntry: hallwayFailed },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText(
      "The device was unavailable, so nothing confirmed it"
    );
    await waitFor(() =>
      expect(summary(canvasElement)).toBe(
        "Failed at “Turn on Lamp power (Hallway lamp)”. 1 of 4 steps ran."
      )
    );
    await expect(
      canvas.getByRole("article", { name: /Turn on .*Failed/u })
    ).toBeVisible();
    await expect(node(canvasElement, "settle")).toHaveAttribute(
      "data-state",
      "not-reached"
    );
  },
};

/** Started by hand a few minutes ago and still inside its wait; the dot breathes. */
export const MotionRunInProgress: Story = {
  name: "Motion · Run in progress",
  tags: ["motion"],
  args: { historyEntry: hallwayRunning },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText(/Waiting until/u);
    await expect(node(canvasElement, "settle")).toHaveAttribute(
      "data-state",
      "running"
    );
    await expect(
      node(canvasElement, "settle").querySelector(
        '[data-slot="pending-command-dot"]'
      )
    ).not.toBeNull();
    await expect(node(canvasElement, "dim")).toHaveAttribute(
      "data-state",
      "upcoming"
    );
  },
};

/** A Run from an older revision draws that revision's snapshot: a 5-minute wait and no dimming. */
export const RunFromOlderRevision: Story = {
  args: { historyEntry: hallwayOlderRevision },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText("Wait 5 minutes");
    await expect(
      canvasElement.querySelector('[data-node-id="dim"]')
    ).toBeNull();
    await expect(summary(canvasElement)).toBe("Finished. 3 of 3 steps ran.");
  },
};

/** Dark outside: the Yes side ran. */
export const RunPorchYes: Story = {
  args: { document: porchDocument, historyEntry: porchDark },
  play: async ({ canvas, canvasElement }) => {
    await findEvidence(
      canvasElement,
      /Illuminance \(Porch sensor\) was 4\slx/u
    );
    await expect(
      canvasElement.querySelector('[data-side-id="dark/then"]')
    ).toHaveAttribute("data-taken", "taken");
    await expect(canvas.getByText("Taken:")).toBeInTheDocument();
  },
};

/** Light outside with the house locked: the No side sent the message. */
export const RunPorchNo: Story = {
  args: { document: porchDocument, historyEntry: porchLight },
  play: async ({ canvasElement }) => {
    await findEvidence(
      canvasElement,
      /Front door \(Front door lock\) was locked/u
    );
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

/** A quiet night: every check found nothing to do. */
export const RunGoodnightClean: Story = {
  args: { document: goodnightDocument, historyEntry: goodnightClean },
  play: async ({ canvas, canvasElement }) => {
    const accepted = await canvas.findAllByText(
      "Accepted by the provider; delivery isn't confirmed"
    );
    await expect(accepted.length).toBeGreaterThan(0);
    await expect(summary(canvasElement)).toMatch(
      /^Finished\. \d+ of 30 steps ran\.$/u
    );
  },
};

/** The garage was open: closing was sent but not confirmed, and the door stayed open. */
export const RunGoodnightGarage: Story = {
  args: { document: goodnightDocument, historyEntry: goodnightGarage },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText("Sent; this kind of change isn't confirmed");
    await expect(node(canvasElement, "garage-alert")).toHaveAttribute(
      "data-state",
      "done"
    );
  },
};

/** Locking failed, so nothing after it ran. */
export const RunGoodnightFailedAtLock: Story = {
  args: { document: goodnightDocument, historyEntry: goodnightLockFailed },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText(
      "The device was unavailable, so nothing confirmed it"
    );
    await waitFor(() =>
      expect(summary(canvasElement)).toBe(
        "Failed at “Lock Front door (Front door lock)”. 2 of 30 steps ran."
      )
    );
    await expect(node(canvasElement, "goodnight")).toHaveAttribute(
      "data-state",
      "not-reached"
    );
  },
};

export const RunGoodnightFailedAtLockPhone: Story = {
  args: { document: goodnightDocument, historyEntry: goodnightLockFailed },
  globals: phone,
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText(
      "The device was unavailable, so nothing confirmed it"
    );
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** Started early from the bedside button; the schedule Trigger sits quieter. */
export const RunGoodnightBedside: Story = {
  args: { document: goodnightDocument, historyEntry: goodnightBedside },
  play: async ({ canvas, canvasElement }) => {
    await expect(
      await canvas.findByRole("article", {
        name: /Started when Button \(Bedside button\) sent “single press”/u,
      })
    ).toBeVisible();
    await expect(
      canvasElement.querySelector('[data-matched="false"]')
    ).toHaveTextContent("Every day at 10:30 PM");
  },
};

/** A cold night: the heating check took its second choice. */
export const RunGoodnightSecondChoice: Story = {
  args: { document: goodnightDocument, historyEntry: goodnightCold },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText("Choice 2 matched");
    await expect(
      canvasElement.querySelector('[data-side-id="heating/branch/cold"]')
    ).toHaveAttribute("data-taken", "taken");
  },
};

/** Started by hand with the admission check bypassed. */
export const RunGoodnightManualBypass: Story = {
  args: { document: goodnightDocument, historyEntry: goodnightManual },
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByText("Started by hand with this check bypassed")
    ).toBeVisible();
    await expect(canvas.getByText("Started by hand")).toBeVisible();
  },
};

/** Hearth restarted during the ten-minute wait; the wait does not resume. */
export const RunGoodnightInterrupted: Story = {
  args: { document: goodnightDocument, historyEntry: goodnightInterrupted },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText("Hearth restarted");
    await expect(node(canvasElement, "settle")).toHaveAttribute(
      "data-state",
      "interrupted"
    );
    await expect(summary(canvasElement)).toMatch(
      /^Stopped at “Wait 10 minutes”: Hearth restarted\./u
    );
  },
};
