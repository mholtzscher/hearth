import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, waitFor, within } from "storybook/test";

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
  hallwayManual,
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

// Runs: the path a retained Run took, drawn on its own snapshot. A card adds
// at most one line, only when the Run did something the plan does not say.

const summary = (canvasElement: HTMLElement) =>
  canvasElement.querySelector('[data-slot="automation-graph-summary"]')
    ?.textContent;
const node = (canvasElement: HTMLElement, id: string) => {
  const found = canvasElement.querySelector<HTMLElement>(
    `[data-slot="graph-node"][data-node-id="${id}"]`
  );
  if (!found) {
    throw new Error(`No node ${id}`);
  }
  return found;
};
/** The one line a Run added to a card, or undefined when it added none. */
const cardLine = (canvasElement: HTMLElement, id: string) =>
  node(canvasElement, id)
    .querySelector('[data-slot="graph-node-status"]')
    ?.textContent?.replaceAll(" ", " ");
/** Waits until a node's card line reads `text`. */
const findLine = (canvasElement: HTMLElement, id: string, text: string) =>
  waitFor(() => expect(cardLine(canvasElement, id)).toBe(text));
/** An element's height with its vertical margins. */
const block = (element: Element) => {
  const style = getComputedStyle(element);
  return (
    element.getBoundingClientRect().height +
    Number(style.marginTop.replace("px", "")) +
    Number(style.marginBottom.replace("px", ""))
  );
};
/** Opens a node's details and returns the surface it opened. */
const openDetails = async (canvasElement: HTMLElement, name: string) => {
  const body = within(canvasElement.ownerDocument.body);
  const [target] = await within(canvasElement).findAllByRole("button", {
    name: `Details: ${name}`,
  });
  if (!target) {
    throw new Error(`No details for ${name}`);
  }
  await userEvent.click(target);
  return within(await body.findByRole("dialog"));
};

/** Last evening's Run: every Step worked, so no card adds anything. */
export const RunHallwaySucceeded: Story = {
  args: { historyEntry: hallwaySucceeded },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByRole("link", { name: "Lamp brightness (Hallway lamp)" });
    await expect(summary(canvasElement)).toMatch(
      /^Nov \d+, \d+:30\s[AP]M · Finished\. 4 of 4 steps ran\.$/u
    );
    await expect(cardLine(canvasElement, "lamp-on")).toBeUndefined();
    await expect(cardLine(canvasElement, "#start")).toBeUndefined();
    await expect(
      canvas.getByRole("article", { name: /Turn on .*\s?, done$/u })
    ).toHaveAttribute("data-state", "done");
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
  play: async ({ canvas, canvasElement }) => {
    await findLine(canvasElement, "#admission", "No · was on");
    await expect(summary(canvasElement)).toMatch(
      /· Didn't run: the Only if check said no\.$/u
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
export const RunHallwayFailedAtFirstCommand: Story = {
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
export const RunStartedByHand: Story = {
  args: { historyEntry: hallwayManual },
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "#start", "Started by hand");
    await findLine(canvasElement, "#admission", "Yes · was off");
    await expect(summary(canvasElement)).toMatch(
      /^Nov \d+, \d+:15\s[AP]M · Finished/u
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
    await expect(summary(canvasElement)).toMatch(
      /· Finished\. 3 of 3 steps ran\.$/u
    );
  },
};

/** Dark outside: the Yes side ran. */
export const RunPorchYes: Story = {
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
export const RunPorchNo: Story = {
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

/**
 * A quiet night: every check found nothing to do. Beside its plan, the Run
 * adds only the summary and one line per check it answered.
 */
export const RunGoodnightClean: Story = {
  args: { document: goodnightDocument, historyEntry: goodnightClean },
  render: (args) => (
    <div className="grid gap-10">
      {/* The plan is only a ruler here; it stays out of the accessibility tree. */}
      <div data-testid="plan" inert>
        <AutomationGraph document={args.document} headingLevel={2} />
      </div>
      <div data-testid="run">
        <AutomationGraph {...args} />
      </div>
    </div>
  ),
  play: async ({ canvas, canvasElement }) => {
    const run = within(canvas.getByTestId("run"));
    await run.findAllByText("No · was off");
    const height = (testId: string) =>
      canvas
        .getByTestId(testId)
        .querySelector('[data-slot="automation-graph"]')
        ?.getBoundingClientRect().height ?? 0;
    const lines = [
      ...canvas
        .getByTestId("run")
        .querySelectorAll('[data-slot="graph-node-status"]'),
    ];
    await expect(
      lines.every((line) => line.closest('[data-kind="check"]'))
    ).toBeTruthy();
    const added = [
      ...lines,
      canvasElement.querySelector('[data-slot="automation-graph-summary"]'),
    ].reduce((sum, element) => sum + (element ? block(element) : 0), 0);
    await expect(height("run")).toBeLessThanOrEqual(height("plan") + added + 1);
  },
};

/** The garage was open: closing was sent and the door stayed open, so it sent the alert. */
export const RunGoodnightGarage: Story = {
  args: { document: goodnightDocument, historyEntry: goodnightGarage },
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "garage-open", "Yes · was fully open");
    await expect(cardLine(canvasElement, "close-garage")).toBeUndefined();
    await expect(cardLine(canvasElement, "garage-alert")).toBeUndefined();
    await expect(node(canvasElement, "garage-alert")).toHaveAttribute(
      "data-state",
      "done"
    );
  },
};

/** Locking failed, so nothing after it ran. */
export const RunGoodnightFailedAtLock: Story = {
  args: { document: goodnightDocument, historyEntry: goodnightLockFailed },
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "lock", "Failed: the device was unavailable");
    await waitFor(() =>
      expect(summary(canvasElement)).toMatch(
        /· Failed at “Lock Front door \(Front door lock\)”\. 2 of 30 steps ran\.$/u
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
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "lock", "Failed: the device was unavailable");
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/**
 * Started early from the bedside button. With several Triggers, the one that
 * started it stays full strength and the schedule goes quiet.
 */
export const RunGoodnightBedside: Story = {
  args: { document: goodnightDocument, historyEntry: goodnightBedside },
  play: async ({ canvas, canvasElement }) => {
    await expect(
      await canvas.findByRole("article", {
        name: /sends “single press” \(started it\)\s?, done$/u,
      })
    ).toBeVisible();
    await expect(cardLine(canvasElement, "#start")).toBeUndefined();
    await expect(
      canvasElement.querySelector('[data-matched="false"]')
    ).toHaveTextContent("Every day at 10:30 PM");
  },
};

/** A cold night: the heating check took its second choice. */
export const RunGoodnightSecondChoice: Story = {
  args: { document: goodnightDocument, historyEntry: goodnightCold },
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "heating", "Choice 2 · was 3 °C");
    await expect(
      canvasElement.querySelector('[data-side-id="heating/branch/cold"]')
    ).toHaveAttribute("data-taken", "taken");
  },
};

/** Started by hand with the admission check bypassed. */
export const RunGoodnightManualBypass: Story = {
  args: { document: goodnightDocument, historyEntry: goodnightManual },
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "#admission", "Not checked: started by hand");
    await expect(cardLine(canvasElement, "#start")).toBe("Started by hand");
  },
};

/** Hearth restarted during the ten-minute wait; the wait does not resume. */
export const RunGoodnightInterrupted: Story = {
  args: { document: goodnightDocument, historyEntry: goodnightInterrupted },
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "settle", "Stopped: Hearth restarted");
    await expect(node(canvasElement, "settle")).toHaveAttribute(
      "data-state",
      "interrupted"
    );
    await expect(summary(canvasElement)).toMatch(
      /· Stopped at “Wait 10 minutes”: Hearth restarted\./u
    );
  },
};

// Details: pressing a reached card opens what its line leaves out.

/** A Command that worked: the card is silent, its details say how Hearth knows. */
export const RunDetailsWorkedCommand: Story = {
  args: { historyEntry: hallwaySucceeded },
  play: async ({ canvasElement }) => {
    const details = await openDetails(
      canvasElement,
      "Turn on Lamp power (Hallway lamp)"
    );
    await expect(details.getByText("How Hearth knows")).toBeVisible();
    await expect(details.getByText("Configured as")).toBeVisible();
    await expect(
      details.getByRole("link", { name: "Lamp power (Hallway lamp)" })
    ).toBeVisible();
    await userEvent.keyboard("{Escape}");
    await waitFor(() =>
      expect(
        within(canvasElement).getByRole("button", {
          name: "Details: Turn on Lamp power (Hallway lamp)",
        })
      ).toHaveFocus()
    );
  },
};

/** The failed Command's details keep the exact code the card leaves out. */
export const RunDetailsFailedCommand: Story = {
  args: { historyEntry: hallwayFailed },
  play: async ({ canvasElement }) => {
    const details = await openDetails(
      canvasElement,
      "Turn on Lamp power (Hallway lamp)"
    );
    await expect(details.getByText("entity_unavailable")).toBeVisible();
    await expect(
      details.getByText("The device was unavailable, so nothing confirmed it")
    ).toBeVisible();
  },
};

/** A check's details name what was read, Entity included. */
export const RunDetailsCheck: Story = {
  args: { document: goodnightDocument, historyEntry: goodnightGarage },
  play: async ({ canvasElement }) => {
    const details = await openDetails(
      canvasElement,
      "Garage door (Garage door opener) is open"
    );
    await expect(
      details.getAllByRole("link", { name: "Garage door (Garage door opener)" })
        .length
    ).toBeGreaterThan(0);
    await expect(details.getByText(/was fully open/u)).toBeVisible();
  },
};

/** On a phone, details open as a bottom sheet. */
export const RunDetailsPhoneSheet: Story = {
  args: { historyEntry: hallwayFailed },
  globals: phone,
  play: async ({ canvasElement }) => {
    await openDetails(canvasElement, "Turn on Lamp power (Hallway lamp)");
    await expect(
      canvasElement.ownerDocument.querySelector('[data-placement="bottom"]')
    ).toBeVisible();
  },
};
