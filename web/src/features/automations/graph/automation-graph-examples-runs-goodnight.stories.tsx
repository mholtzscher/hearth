import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, waitFor, within } from "storybook/test";

import {
  goodnightDocument,
  hallwayDocument,
} from "../../../../.storybook/automation-graph-fixtures";
import {
  goodnightBedside,
  goodnightClean,
  goodnightCold,
  goodnightGarage,
  goodnightInterrupted,
  goodnightLockFailed,
  goodnightManual,
} from "../../../../.storybook/automation-run-fixtures";
import { expectNoHorizontalOverflow } from "../../../../.storybook/play";
import { AutomationGraph } from "./automation-graph";
import {
  graphMeta,
  block,
  cardLine,
  findLine,
  node,
  phone,
  summary,
} from "./graph-story-helpers";

const meta = {
  title: "Components/Automations/Graph/Examples/Runs/Goodnight",
  component: AutomationGraph,
  tags: ["ai-generated"],
  decorators: graphMeta.decorators,
  args: { document: hallwayDocument, headingLevel: 2 },
  beforeEach: graphMeta.beforeEach,
  parameters: {
    docs: {
      description: {
        component: "Goodnight's retained Runs through its nested checks.",
      },
    },
  },
} satisfies Meta<typeof AutomationGraph>;
export default meta;
type Story = StoryObj<typeof meta>;

/**
 * A quiet night: every check found nothing to do. Beside its plan, the Run
 * adds only the summary and one line per check it answered.
 */
export const QuietNight: Story = {
  name: "A quiet night",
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
export const GarageOpen: Story = {
  name: "Garage open",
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
export const FailedAtLock: Story = {
  name: "Failed at the lock",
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

export const FailedAtLockPhone: Story = {
  name: "Failed at the lock on a phone",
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
export const StartedByBedsideButton: Story = {
  name: "Started by the bedside button",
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
export const SecondChoice: Story = {
  name: "Second choice",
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
export const ManualBypass: Story = {
  name: "By hand, Only if bypassed",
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
export const Interrupted: Story = {
  name: "Interrupted",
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
