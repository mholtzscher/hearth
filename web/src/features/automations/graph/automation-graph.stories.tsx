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
  goodnightGarageStopped,
  goodnightInterrupted,
  goodnightLockFailed,
  goodnightManual,
  goodnightRunning,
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
    // Four Steps: too short for Summary, so it offers no choice.
    await expect(
      canvas.queryByRole("group", { name: "Graph detail" })
    ).not.toBeInTheDocument();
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
  play: async ({ canvas, canvasElement }) => {
    await expect(
      await canvas.findByRole("link", { name: "Motion (Porch sensor)" })
    ).toBeVisible();
    await expect(await canvas.findByText(/is below 10\slx/u)).toBeVisible();
    await expect(canvas.getByRole("list", { name: "No" })).toBeVisible();
    await expect(canvas.getByText("No: carry on")).toBeVisible();
    await expect(
      canvas.queryByRole("group", { name: "Graph detail" })
    ).not.toBeInTheDocument();
    await expect(
      canvasElement.querySelector('[data-slot="graph-node-sides"]')
    ).toBeNull();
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
  args: { document: goodnightDocument, detail: "every-step" },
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
  args: { document: goodnightDocument, detail: "every-step" },
  globals: phone,
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText(/to heat at 19\s°C and cool at 24\s°C/u);
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** The same routine exactly as configured, as a page will offer it. */
export const GoodnightExactWording: Story = {
  args: { document: goodnightDocument, detail: "every-step", wording: "exact" },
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
    await waitFor(() =>
      expect(summary(canvasElement)).toMatch(
        /^Nov \d+, \d+:15\s[AP]M · Finished/u
      )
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
    await waitFor(() =>
      expect(summary(canvasElement)).toMatch(
        /· Finished\. 3 of 3 steps ran\.$/u
      )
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
  args: {
    document: goodnightDocument,
    detail: "every-step",
    historyEntry: goodnightClean,
  },
  render: (args) => (
    <div className="grid gap-10">
      {/* The plan is only a ruler here; it stays out of the accessibility tree. */}
      <div data-testid="plan" inert>
        <AutomationGraph
          document={args.document}
          detail="every-step"
          headingLevel={2}
        />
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
  args: {
    document: goodnightDocument,
    detail: "every-step",
    historyEntry: goodnightGarage,
  },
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
  args: {
    document: goodnightDocument,
    detail: "every-step",
    historyEntry: goodnightLockFailed,
  },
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
  args: {
    document: goodnightDocument,
    detail: "every-step",
    historyEntry: goodnightLockFailed,
  },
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
  args: {
    document: goodnightDocument,
    detail: "every-step",
    historyEntry: goodnightBedside,
  },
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
  args: {
    document: goodnightDocument,
    detail: "every-step",
    historyEntry: goodnightCold,
  },
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "heating", "Choice 2 · was 3 °C");
    await expect(
      canvasElement.querySelector('[data-side-id="heating/branch/cold"]')
    ).toHaveAttribute("data-taken", "taken");
  },
};

/** Started by hand with the admission check bypassed. */
export const RunGoodnightManualBypass: Story = {
  args: {
    document: goodnightDocument,
    detail: "every-step",
    historyEntry: goodnightManual,
  },
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "#admission", "Not checked: started by hand");
    await expect(cardLine(canvasElement, "#start")).toBe("Started by hand");
  },
};

/** Hearth restarted during the ten-minute wait; the wait does not resume. */
export const RunGoodnightInterrupted: Story = {
  args: {
    document: goodnightDocument,
    detail: "every-step",
    historyEntry: goodnightInterrupted,
  },
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "settle", "Stopped: Hearth restarted");
    await expect(node(canvasElement, "settle")).toHaveAttribute(
      "data-state",
      "interrupted"
    );
    await waitFor(() =>
      expect(summary(canvasElement)).toMatch(
        /· Stopped at “Wait 10 minutes”: Hearth restarted\./u
      )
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
  args: {
    document: goodnightDocument,
    detail: "every-step",
    historyEntry: goodnightGarage,
  },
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

// Summary: a long plan folds its checks and runs of like actions.

const graphOf = (canvasElement: HTMLElement) => {
  const found = canvasElement.querySelector<HTMLElement>(
    '[data-slot="automation-graph"]'
  );
  if (!found) {
    throw new Error("No graph");
  }
  return found;
};
const foldControl = (canvasElement: HTMLElement, id: string) =>
  canvasElement.querySelector<HTMLElement>(`[data-fold-control="${id}"]`);
/** Presses a fold control and waits for it to redraw as the other word. */
const pressFold = async (
  canvasElement: HTMLElement,
  id: string,
  next: "Expand" | "Collapse"
) => {
  const control = foldControl(canvasElement, id);
  if (!control) {
    throw new Error(`No fold control for ${id}`);
  }
  await userEvent.click(control);
  await waitFor(() => expect(foldControl(canvasElement, id)).toHaveFocus());
  await expect(foldControl(canvasElement, id)).toHaveTextContent(next);
};
const forkIds = (canvasElement: HTMLElement) =>
  [
    ...canvasElement.querySelectorAll<HTMLElement>('[data-slot="graph-fork"]'),
  ].map((fork) => fork.dataset.forkId);
const stackedRails = (canvasElement: HTMLElement) =>
  [...canvasElement.querySelectorAll('[data-slot="graph-fork-rail"]')].filter(
    (rail) => getComputedStyle(rail).display !== "none"
  ).length;

/**
 * Thirty Steps open in Summary: every check folds to one node with a line per
 * side, and the three lights going off fold into one action.
 */
export const GoodnightSummary: Story = {
  args: { document: goodnightDocument },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText(/^Yes: close Garage door/u);
    await expect(
      canvas.getByRole("button", { name: "Summary", pressed: true })
    ).toBeVisible();
    await expect(
      canvas.getByText("Checks are collapsed. Expand one to see inside.")
    ).toBeVisible();
    // Only the admission check stays a fork; it costs no height.
    await expect(forkIds(canvasElement)).toStrictEqual(["#admission"]);
    await expect(
      canvasElement.querySelectorAll('[data-slot="graph-node"]')
    ).toHaveLength(14);
    await expect(
      graphOf(canvasElement).getBoundingClientRect().height
    ).toBeLessThanOrEqual(1800);
  },
};

/** On a phone, Summary is one clean column: no fork stacks until one is opened. */
export const GoodnightSummaryPhone: Story = {
  args: { document: goodnightDocument },
  globals: phone,
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText(/^Yes: close Garage door/u);
    await expect(stackedRails(canvasElement)).toBe(0);
    await expect(
      graphOf(canvasElement).getBoundingClientRect().height
    ).toBeLessThanOrEqual(2000);
    await expectNoHorizontalOverflow(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: "Expand all" }));
    await waitFor(() => expect(stackedRails(canvasElement)).toBeGreaterThan(0));
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** One check opened in place; the check inside it stays folded. */
export const SummaryCheckOpened: Story = {
  args: { document: goodnightDocument },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText(/^Yes: close Garage door/u);
    const folded = foldControl(
      canvasElement,
      "garage-open"
    )?.getBoundingClientRect();
    await pressFold(canvasElement, "garage-open", "Collapse");
    await expect(forkIds(canvasElement)).toStrictEqual([
      "#admission",
      "garage-open",
    ]);
    // The control keeps its size when its word changes.
    const opened = foldControl(
      canvasElement,
      "garage-open"
    )?.getBoundingClientRect();
    await expect([opened?.width, opened?.height]).toStrictEqual([
      folded?.width,
      folded?.height,
    ]);
    await expect(
      foldControl(canvasElement, "garage-still-open")
    ).toHaveTextContent("Expand");
    await pressFold(canvasElement, "garage-open", "Expand");
    await expect(forkIds(canvasElement)).toStrictEqual(["#admission"]);
  },
};

/** A check opened inside an opened check; nothing else opens. */
export const SummaryNestedCheckOpened: Story = {
  args: { document: goodnightDocument },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText(/^Yes: close Garage door/u);
    await pressFold(canvasElement, "garage-open", "Collapse");
    await pressFold(canvasElement, "garage-still-open", "Collapse");
    await expect(forkIds(canvasElement)).toStrictEqual([
      "#admission",
      "garage-open",
      "garage-still-open",
    ]);
  },
};

/** Expand all draws every check and group; Collapse all collapses them again. Focus stays put. */
export const SummaryOpenAll: Story = {
  args: { document: goodnightDocument },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText(/^Yes: close Garage door/u);
    const openAll = canvas.getByRole("button", { name: "Expand all" });
    await userEvent.click(openAll);
    await waitFor(() => expect(forkIds(canvasElement)).toHaveLength(10));
    await expect(openAll).toHaveFocus();
    await expect(node(canvasElement, "tv-off")).toBeVisible();
    const foldAll = canvas.getByRole("button", { name: "Collapse all" });
    await userEvent.click(foldAll);
    await waitFor(() => expect(forkIds(canvasElement)).toHaveLength(1));
    await expect(foldAll).toHaveFocus();
  },
};

/** "Turn off 3 things" opened into its three actions. */
export const SummaryActionGroupOpened: Story = {
  args: { document: goodnightDocument },
  play: async ({ canvas, canvasElement }) => {
    await expect(await canvas.findByText("Turn off 3 things")).toBeVisible();
    await pressFold(canvasElement, "#group/living-off", "Collapse");
    await expect(
      ["living-off", "kitchen-off", "tv-off"].map(
        (id) => node(canvasElement, id).dataset.nodeId
      )
    ).toStrictEqual(["living-off", "kitchen-off", "tv-off"]);
    await expect(
      canvas.queryByText("Turn off 3 things")
    ).not.toBeInTheDocument();
  },
};

/** The garage Run in Summary: each folded check gives its answer and the side it took. */
export const SummaryGarageRun: Story = {
  args: { document: goodnightDocument, historyEntry: goodnightGarage },
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "garage-open", "Yes · was fully open");
    const sides = node(canvasElement, "garage-open").querySelectorAll("li");
    await expect(sides[0]).toHaveAttribute("data-taken", "taken");
    await expect(sides[0]).toHaveTextContent(/\(taken\)$/u);
    await expect(sides[1]).toHaveAttribute("data-taken", "not-taken");
    // The path runs straight through the folded check to the next node.
    await expect(
      canvasElement.querySelector(
        '[data-slot="graph-sequence-item"]:has(> [data-node-id="#group/living-off"])'
      )
    ).toHaveAttribute("data-taken", "taken");
    await expect(
      canvasElement.querySelector('[data-slot="graph-jump"]')
    ).toBeNull();
  },
};

/** Locking failed: everything after it folds into one stub, which Show them opens. */
export const SummaryFailedAtLock: Story = {
  args: { document: goodnightDocument, historyEntry: goodnightLockFailed },
  play: async ({ canvas, canvasElement }) => {
    await findLine(canvasElement, "lock", "Failed: the device was unavailable");
    await expect(canvas.getByText("Not reached: 28 more steps")).toBeVisible();
    await userEvent.click(canvas.getByRole("button", { name: "Show them" }));
    await waitFor(() =>
      expect(node(canvasElement, "lock-check")).toHaveFocus()
    );
    await expect(canvas.queryByText(/^Not reached:/u)).not.toBeInTheDocument();
    await userEvent.click(
      canvas.getByRole("button", { name: "Jump to where it stopped" })
    );
    await expect(
      within(node(canvasElement, "lock")).getByRole("button", {
        name: "Details: Lock Front door (Front door lock)",
      })
    ).toHaveFocus();
  },
};

/**
 * Hearth restarted during the wait inside the garage check: Summary opens down
 * to it and keeps it open, and each level's unreached rest folds.
 */
export const SummaryStoppedInsideCheck: Story = {
  args: { document: goodnightDocument, historyEntry: goodnightGarageStopped },
  play: async ({ canvas, canvasElement }) => {
    await findLine(canvasElement, "garage-wait", "Stopped: Hearth restarted");
    await expect(forkIds(canvasElement)).toStrictEqual([
      "#admission",
      "garage-open",
    ]);
    // Where it stopped cannot be folded away while the Run is drawn.
    await expect(foldControl(canvasElement, "garage-open")).toBeNull();
    await expect(
      canvas.getByText(/Where it stopped stays expanded\./u)
    ).toBeVisible();
    await expect(canvas.getByText("Not reached: 2 more steps")).toBeVisible();
    await userEvent.click(canvas.getByRole("button", { name: "Collapse all" }));
    await expect(node(canvasElement, "garage-wait")).toBeVisible();
    await userEvent.click(
      canvas.getByRole("button", { name: "Jump to where it stopped" })
    );
    await expect(
      within(node(canvasElement, "garage-wait")).getByRole("button", {
        name: "Details: Wait 30 seconds",
      })
    ).toHaveFocus();
  },
};

/** Tonight's Run, waiting after closing the garage: the running step stays expanded. */
export const SummaryRunInProgress: Story = {
  args: { document: goodnightDocument, historyEntry: goodnightRunning },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText(/^Waiting until \d/u);
    await expect(forkIds(canvasElement)).toContain("garage-open");
    await expect(
      canvas.getByText(/The running step stays expanded\./u)
    ).toBeVisible();
    await expect(canvas.queryByText(/^Not reached:/u)).not.toBeInTheDocument();
    await userEvent.click(
      canvas.getByRole("button", { name: "Jump to where it is" })
    );
    await expect(
      within(node(canvasElement, "garage-wait")).getByRole("button", {
        name: "Details: Wait 30 seconds",
      })
    ).toHaveFocus();
  },
};
